import os
os.environ['OMP_NUM_THREADS'] = '1'
os.environ['OPENBLAS_NUM_THREADS'] = '1'
os.environ['VECLIB_MAXIMUM_THREADS'] = '1'

import argparse
import json
import hashlib
import importlib.metadata
from pathlib import Path
from itertools import combinations
from time import perf_counter

import joblib
import numpy as np
import pandas as pd
from threadpoolctl import threadpool_limits

from evaluation import CUTOFFS, EMBARGO, prepare_training


from features import feature_table as make_features
from learning import fit_models

MAX_FPR = 0.10


def operating_curves(predictions, outcomes):
    frame = predictions.sort_values(['episode_id', 't_sec'])
    meta = frame.groupby('episode_id', sort=True).first()
    answers = outcomes.set_index('episode_id').loc[meta.index]
    n = len(meta)
    assert len(frame) == n * 31
    thresholds = np.r_[np.linspace(0, .99, 100), 1.01]
    rows = []
    cells = [(meta.fold.to_numpy() == fold) & (answers.source.to_numpy() == source)
             for fold in sorted(meta.fold.unique()) for source in ('event', 'stream')]
    for name in [c for c in predictions if c not in ('episode_id', 't_sec', 'fold')]:
        score = frame[name].to_numpy().reshape(n, 31)
        hit = score[:, :, None] >= thresholds[None, None, :]
        has_alarm = hit.any(axis=1)
        first = np.where(has_alarm, hit.argmax(axis=1), np.inf)
        positive = answers.label.to_numpy() == 1
        timely = has_alarm & positive[:, None] & (first + 3 <= answers.onset_after_trigger_s.to_numpy()[:, None])
        false = has_alarm & ~positive[:, None]
        cell_f2, cell_recall, cell_fpr = [], [], []
        for cell in cells:
            tp, alarms = timely[cell].sum(axis=0), has_alarm[cell].sum(axis=0)
            positives = int(positive[cell].sum())
            negatives = int((~positive[cell]).sum())

            cell_f2.append(5 * tp / np.maximum(4 * positives + alarms, 1))
            cell_recall.append(tp / max(positives, 1))
            cell_fpr.append(false[cell].sum(axis=0) / max(negatives, 1))
        for j, threshold in enumerate(thresholds):
            rows.append({'candidate': name, 'threshold': float(threshold),
                         'macro_f2': float(np.mean(cell_f2, axis=0)[j]),
                         'worst_f2': float(np.min(cell_f2, axis=0)[j]),
                         'macro_recall': float(np.mean(cell_recall, axis=0)[j]),
                         'macro_fpr': float(np.mean(cell_fpr, axis=0)[j]),
                         'max_fold_fpr': float(np.max(cell_fpr, axis=0)[j]),
                         'timely': int(timely[:, j].sum()), 'false': int(false[:, j].sum()),
                         'late': int((has_alarm[:, j] & positive & ~timely[:, j]).sum())})
    return pd.DataFrame(rows)


def candidate_scores(parts):
    predictions = pd.concat(parts, ignore_index=True)
    for a, b in combinations(('logistic', 'boosting', 'forest'), 2):
        for weight in (.25, .5, .75):
            predictions[f'{a}+{b}@{weight}'] = weight * predictions[a] + (1-weight) * predictions[b]
        predictions[f'{a}+{b}@max'] = np.maximum(predictions[a], predictions[b])
        predictions[f'{a}+{b}@min'] = np.minimum(predictions[a], predictions[b])
    return predictions


def fingerprint(data):
    names = ('train_snapshots', 'train_outcomes', 'continuous_train_snapshots',
             'continuous_train_outcomes', 'continuous_train_windows')
    files = [data / (name + '.csv') for name in names]
    files += [Path(__file__).with_name(name) for name in ('features.py', 'learning.py', 'evaluation.py', 'research.py')]
    result = {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in files}
    result['packages'] = {name: importlib.metadata.version(name) for name in
                          ('numpy', 'pandas', 'scikit-learn', 'scipy', 'joblib')}
    return result


def run(data=Path('data'), output=Path('experiments'), fresh=False):
    output.mkdir(parents=True, exist_ok=True)
    read = lambda name: pd.read_csv(data / (name + '.csv'))
    snapshots, outcomes, groups = prepare_training(read('train_snapshots'), read('train_outcomes'),
        read('continuous_train_snapshots'), read('continuous_train_outcomes'), read('continuous_train_windows'))
    start_clock = perf_counter()
    cache_path = output / 'train_oof_predictions.joblib'
    manifest = output / 'train_cache_manifest.json'
    signature = fingerprint(data)
    reuse = cache_path.exists() and manifest.exists() and not fresh
    reuse = reuse and json.loads(manifest.read_text()) == signature
    cached = joblib.load(cache_path) if reuse else {}
    cached = {(key if len(key) == 4 else (*key, 'episode', 30)): value for key, value in cached.items()}
    configs = [(kind, target, 'episode', 30) for kind in ('aggregate', 'spatial')
               for target in ('opportunity', 'event', 'censored')]
    configs += [('spatial', target, 'group', 30) for target in ('event', 'censored')]
    configs += [('spatial', 'event', 'group', age) for age in (0, 3, 5, 10)]
    curves_all, best_all, feature_cache = [], [], {}
    for kind, target, weighting, max_age in configs:
        key = (kind, target, weighting, max_age)
        if key not in cached:
            if kind not in feature_cache:
                feature_cache[kind] = make_features(snapshots, kind)
            meta, x = feature_cache[kind]
            row_groups = outcomes.set_index('episode_id').loc[meta.episode_id, 'group'].to_numpy()
            parts = []
            for fold, (start, end) in enumerate(zip(CUTOFFS[:-1], CUTOFFS[1:]), 1):
                train_groups = groups.index[groups.end < start - EMBARGO]
                valid_groups = groups.index[(groups.start >= start + EMBARGO) & (groups.end < end - EMBARGO)]
                train = np.isin(row_groups, train_groups)
                valid = np.isin(row_groups, valid_groups)
                models = fit_models(x[train], meta.loc[train], outcomes, target, weighting, max_age)
                p = meta.loc[valid].copy()
                p['fold'] = fold
                with threadpool_limits(limits=1):
                    for name, model in models.items():
                        p[name] = model.predict_proba(x[valid])[:, 1]
                        p.loc[p.t_sec > max_age, name] = 0
                parts.append(p)
            cached[key] = candidate_scores(parts)
            joblib.dump(cached, cache_path)
            manifest.write_text(json.dumps(signature, indent=2) + '\n')
        base = cached[key][['episode_id', 't_sec', 'fold', 'logistic', 'boosting', 'forest']]
        predictions = candidate_scores([base])
        curves = operating_curves(predictions, outcomes)
        curves['features'], curves['target'] = kind, target
        curves['weighting'], curves['max_age'] = weighting, max_age
        curves_all.append(curves)
        eligible = curves[curves.max_fold_fpr <= MAX_FPR]
        best = eligible.sort_values(['macro_f2', 'worst_f2', 'threshold'], ascending=False).groupby('candidate', sort=False).head(1)
        best_all.append(best)
        print(f'{key}, {perf_counter()-start_clock:.1f}s', flush=True)
        print(best.head(3).to_string(index=False), flush=True)
    curves = pd.concat(curves_all, ignore_index=True)
    best = pd.concat(best_all).sort_values(['macro_f2', 'worst_f2', 'threshold'], ascending=False)
    curves.to_csv(output / 'train_ablation_curves.csv', index=False)
    best.to_csv(output / 'train_ablation_best.csv', index=False)
    ensemble = best[best.candidate.str.contains('+', regex=False)].iloc[0]
    selection = {k: ensemble[k].item() if isinstance(ensemble[k], np.generic) else ensemble[k]
                 for k in ('candidate','threshold','features','target','weighting','max_age','macro_f2','worst_f2')}
    selection['max_validation_fpr'] = MAX_FPR
    (output / 'train_selection.json').write_text(json.dumps(selection, indent=2) + '\n')
    print('TRAIN-ONLY SELECTION',selection,flush=True)
    print(best.head(15).to_string(index=False),flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description='Сравнение вариантов только на train.')
    parser.add_argument('--data-dir', type=Path, default=Path('data'))
    parser.add_argument('--output-dir', type=Path, default=Path('experiments'))
    parser.add_argument('--fresh', action='store_true', help='Ignore the verified train prediction cache')
    args = parser.parse_args()
    run(args.data_dir, args.output_dir, args.fresh)
