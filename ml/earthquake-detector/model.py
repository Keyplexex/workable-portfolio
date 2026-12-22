from copy import deepcopy
from pathlib import Path

import joblib
import numpy as np
import pandas as pd
from threadpoolctl import threadpool_limits

from features import CausalFeatures, SpatialFeatures, FEATURE_COLUMNS, feature_engine, input_columns, phase_gate_mask
from features import feature_table as _feature_table
from learning import fit_models


REFERENCE_DESIGN = {'features': 'spatial', 'target': 'event', 'weighting': 'group',
                  'max_age': 0, 'models': ['boosting', 'forest'], 'fusion': 'mean', 'weight': .5}
DEFAULT_DESIGN = deepcopy(REFERENCE_DESIGN)
DEFAULT_DESIGN.update(phase_gate={'max_fraction': .8, 'min_amplitude': .003},
                      selection_reference='v2')
MODEL_NAMES = tuple(DEFAULT_DESIGN['models']) + ('ensemble',)
MAX_VALIDATION_FPR = .10


def feature_table(snapshots, kind=None):
    return _feature_table(snapshots, kind or DEFAULT_DESIGN['features'])


def predict_components(models, x, design=None):
    design = design or DEFAULT_DESIGN
    eligible = x[:, 0] * 30 <= design['max_age'] + 1e-9
    p = np.zeros((len(x), len(models)))
    if eligible.any():
        with threadpool_limits(limits=1):
            p[eligible] = np.column_stack([m.predict_proba(x[eligible])[:, 1] for m in models])
    if design['fusion'] == 'min':
        ensemble = p.min(axis=1)
    elif design['fusion'] == 'max':
        ensemble = p.max(axis=1)
    else:
        ensemble = design['weight'] * p[:, 0] + (1 - design['weight']) * p[:, 1]
    result = np.column_stack([p, ensemble])
    if 'phase_gate' in design and eligible.any():
        rejected = np.zeros(len(x), dtype=bool)
        rejected[eligible] = phase_gate_mask(x[eligible], design['phase_gate'], design['features'])
        result[rejected] = 0
    if not np.isfinite(result).all() or not ((result >= 0) & (result <= 1)).all():
        raise ValueError('Invalid model scores')
    return result


def train_models(x, row_meta, outcomes, design=None):
    d = design or DEFAULT_DESIGN
    models = fit_models(x, row_meta, outcomes, d['target'], d['weighting'], d['max_age'],
                        d['models'], d.get('parameters'))
    return [models[name] for name in d['models']]


class Model:
    def __init__(self, design=None):
        self.design = deepcopy(design or DEFAULT_DESIGN)
        self.models = None
        self.threshold = 1.01
        self.reset()

    def fit(self, event_snapshots, event_outcomes, stream_snapshots,
            stream_outcomes, stream_windows):
        from evaluation import prepare_training, temporal_validation, select_thresholds, metrics, first_alarms
        snapshots, outcomes, groups = prepare_training(
            event_snapshots, event_outcomes, stream_snapshots, stream_outcomes, stream_windows)
        meta, x = feature_table(snapshots, self.design['features'])
        validation, fold_info, windows = temporal_validation(x, meta, outcomes, groups, stream_windows, self.design)
        self.validation_predictions_ = validation
        self.fold_info_ = fold_info
        self.validation_windows_ = windows
        reference_metrics = None
        if self.design.get('selection_reference') == 'v2':
            if self.design['features'] == 'spatial':
                reference_meta, reference_x = meta, x[:, :167]
            else:
                reference_meta, reference_x = feature_table(snapshots, 'spatial')
            reference, _, reference_windows = temporal_validation(
                reference_x, reference_meta, outcomes, groups, stream_windows, REFERENCE_DESIGN)
            reference_selection, _ = select_thresholds(reference, outcomes, reference_windows)
            alarms = first_alarms(reference, 'ensemble', reference_selection['ensemble']['threshold'])
            reference_metrics = metrics(outcomes[outcomes.episode_id.isin(reference.episode_id)], alarms)
        self.reference_metrics_ = reference_metrics
        self.selection_, self.threshold_curves_ = select_thresholds(validation, outcomes, windows, reference_metrics)
        self.threshold = self.selection_['ensemble']['threshold']
        self.models = train_models(x, meta, outcomes, self.design)
        self.reset()

    def reset(self):
        self.features = feature_engine(self.design['features'])
        self.last_seen = {}

    @property
    def input_columns(self):
        return input_columns(self.design['features'])

    def update(self, candidate_id: str, row: pd.DataFrame) -> float:
        if self.models is None:
            raise RuntimeError('Call fit or load before update')
        if len(row) != 1:
            raise ValueError('update requires exactly one row')
        cid = str(candidate_id)
        age = float(row['t_sec'].iloc[0])
        if not np.isfinite(age) or not 0 <= age <= 30:
            raise ValueError('t_sec must be finite and between 0 and 30')
        if cid in self.last_seen and age <= self.last_seen[cid]:
            raise ValueError('Candidate observations must have strictly increasing t_sec')
        if age > self.design['max_age']:
            self.last_seen[cid] = age
            return 0.
        values = row.loc[:, self.input_columns].to_numpy(dtype=float)[0]
        x = self.features.update(cid, values)
        score = float(predict_components(self.models, x.reshape(1, -1), self.design)[0, -1])
        self.last_seen[cid] = age
        return score

    def save(self, path: Path):
        if self.models is None:
            raise RuntimeError('Cannot save an unfitted model')
        joblib.dump({'version': 2, 'models': self.models, 'threshold': self.threshold,
                     'selection': self.selection_, 'design': self.design,
                     'reference_metrics': getattr(self, 'reference_metrics_', None)}, Path(path))

    @classmethod
    def load(cls, path: Path):
        payload = joblib.load(Path(path))
        result = cls()
        if payload['version'] == 1:
            result.design = {'features': 'aggregate', 'target': 'opportunity', 'weighting': 'episode',
                             'max_age': 30, 'models': ['logistic', 'boosting'], 'fusion': 'mean', 'weight': .5}
        elif payload['version'] == 2:
            result.design = payload['design']
        else:
            raise ValueError('Unsupported model format')
        result.models, result.threshold = payload['models'], payload['threshold']
        result.selection_ = payload['selection']
        result.reference_metrics_ = payload.get('reference_metrics')
        result.reset()
        return result
