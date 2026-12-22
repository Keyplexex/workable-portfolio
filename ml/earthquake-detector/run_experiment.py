import argparse
import hashlib
import importlib.metadata
import json
import os
import platform
import sys
from pathlib import Path
from time import perf_counter, perf_counter_ns


os.environ["OMP_NUM_THREADS"] = "1"
os.environ["OPENBLAS_NUM_THREADS"] = "1"
os.environ["VECLIB_MAXIMUM_THREADS"] = "1"
os.environ.setdefault("MPLCONFIGDIR", str(Path(__file__).resolve().parent / ".mplconfig"))

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np
import pandas as pd

from evaluation import episode_results, first_alarms, metrics
from model import Model, feature_table, predict_components
from write_report import write_report


def read(data_dir, name):
    return pd.read_csv(data_dir / (name + ".csv"))


def batch_scores(model, snapshots):
    meta, x = feature_table(snapshots, model.design['features'])
    meta[list(model.design['models']) + ['ensemble']] = predict_components(model.models, x, model.design)
    return meta


def replay(model, stream):
    model.reset()
    alarms, scores, durations, pipeline_durations = [], [], [], []
    warned = set()
    active_window = None
    columns = model.input_columns
    values = stream[columns].to_numpy(dtype=float)
    headers = list(stream[["message_type", "window_id", "episode_id"]].itertuples(index=False, name=None))
    for i, (kind, window_id, cid) in enumerate(headers):
        if kind == "window_start":
            if active_window is not None:
                raise ValueError("Nested recording windows")
            model.reset()
            warned.clear()
            active_window = window_id
        elif kind == "window_end":
            if active_window != window_id:
                raise ValueError("Mismatched window boundary")
            active_window = None
        elif kind == "observation":
            if active_window != window_id:
                raise ValueError("Observation outside its recording window")
            begin_pipeline = perf_counter_ns()
            row = pd.DataFrame([values[i]], columns=columns)
            begin_update = perf_counter_ns()
            score = model.update(cid, row)
            end_update = perf_counter_ns()
            if cid not in warned and score >= model.threshold:
                warned.add(cid)
                alarms.append((cid, int(values[i, 0])))
            end_pipeline = perf_counter_ns()
            durations.append((end_update - begin_update) / 1e6)
            pipeline_durations.append((end_pipeline - begin_pipeline) / 1e6)
            scores.append((cid, int(values[i, 0]), score))
        else:
            raise ValueError(f"Unknown stream message: {kind}")
    if active_window is not None:
        raise ValueError("Unclosed recording window")
    return (pd.DataFrame(alarms, columns=["episode_id", "t_sec"]),
            pd.DataFrame(scores, columns=["episode_id", "t_sec", "online_score"]),
            np.asarray(durations), np.asarray(pipeline_durations))




def figures(curves, selection, episode_tables, out):
    names = tuple(selection)
    colors = dict(zip(names, ["#2563eb", "#e87818", "#15803d"]))
    labels = {'boosting': 'Бустинг', 'forest': 'Случайный лес', 'logistic': 'Логистическая регрессия', 'ensemble': 'Ансамбль'}
    sources = {'event': 'события', 'stream': 'поток'}
    fig, axes = plt.subplots(2, 2, figsize=(12, 8), layout="constrained")
    for col, source in enumerate(("event", "stream")):
        for name in names:
            d = curves[(curves.model == name) & (curves.threshold <= 1)]
            for row, metric in enumerate(("timely_recall", "false_episode_rate")):
                axes[row, col].plot(d.threshold, d[source + "_" + metric], label=labels[name], color=colors[name])
                chosen = d.iloc[np.argmin(abs(d.threshold - selection[name]["threshold"]))]
                axes[row, col].scatter([chosen.threshold], [chosen[source + "_" + metric]], color=colors[name], s=32)
                axes[row, col].set(xlabel="Порог предупреждения", ylabel="Своевременная полнота" if metric == "timely_recall" else "Доля ложных тревог", ylim=(-.02, 1.02))
                axes[row, col].grid(alpha=.2)
        axes[0, col].set_title(f"Проверка на train: {sources[source]}")
        axes[0, col].legend()
    fig.savefig(out / "validation_thresholds.png", dpi=160)
    plt.close(fig)
    fig, axes = plt.subplots(1, 3, figsize=(15, 4), layout="constrained")
    for name in names:
        d = curves[curves.model == name]
        for ax, source in zip(axes[:2], ("event", "stream")):
            ax.plot(d[source + "_false_episode_rate"], d[source + "_timely_recall"], label=labels[name], color=colors[name])
            chosen = d.iloc[np.argmin(abs(d.threshold - selection[name]["threshold"]))]
            ax.scatter([chosen[source + "_false_episode_rate"]], [chosen[source + "_timely_recall"]], color=colors[name])
            ax.set(xlabel="Ложные / отрицательные случаи", ylabel="Своевременные / все положительные", title=sources[source])
            ax.grid(alpha=.2)
        axes[2].plot(d.threshold, d.macro_f2, color=colors[name], label=labels[name])
        axes[2].axvline(selection[name]["threshold"], color=colors[name], alpha=.4, linestyle="--")
    axes[0].legend()
    axes[2].scatter([], [], label='Допустимые пороги: FPR ≤ 10%')
    for name in names:
        eligible = curves[(curves.model == name) & curves.eligible]
        axes[2].scatter(eligible.threshold, eligible.macro_f2, s=10, color=colors[name])
    axes[2].set(xlabel="Порог предупреждения", ylabel="Средний F₂", title="Выбор при FPR ≤ 10% в каждом блоке")
    axes[2].grid(alpha=.2)
    fig.savefig(out / "validation_tradeoff.png", dpi=160)
    plt.close(fig)
    fig, axes = plt.subplots(1, 2, figsize=(11, 4), layout="constrained")
    for ax, source in zip(axes, ("event", "stream")):
        for name in names:
            r = episode_tables[(source, name)]
            lead = np.sort(r.loc[r.timely, "lead_s"].to_numpy())
            if len(lead):
                ax.step(np.r_[3, lead], np.r_[0, np.arange(1, len(lead) + 1) / len(lead)],
                        where="post", marker="o", markersize=4,
                        label=f"{labels[name]} (n={len(lead)})", color=colors[name])
            else:
                ax.plot([], [], label=f"{labels[name]} (нет своевременных)", color=colors[name], linestyle=":")
        ax.set(title=f"Test: {sources[source]}", xlabel="Запас времени, с", ylabel="Эмпирическая функция распределения", ylim=(-.02, 1.05))
        ax.axvline(3, linestyle="--", color="gray")
        ax.grid(alpha=.2)
        ax.legend()
    fig.savefig(out / "test_lead_times.png", dpi=160)
    plt.close(fig)


def latency_summary(values):
    return {"mean_ms": float(np.mean(values)), "median_ms": float(np.median(values)),
            "p95_ms": float(np.quantile(values, .95)), "p99_ms": float(np.quantile(values, .99)),
            "max_ms": float(np.max(values))}


def main():
    parser = argparse.ArgumentParser(description='Обучение, проверка и воспроизведение потока.')
    parser.add_argument("--data-dir", type=Path, default=Path("data"))
    parser.add_argument("--output-dir", type=Path, default=Path("artifacts"))
    parser.add_argument("--report", type=Path, default=Path("report.md"))
    args = parser.parse_args()
    out, data = args.output_dir, args.data_dir
    out.mkdir(parents=True, exist_ok=True)
    start = perf_counter()
    print("Training and temporal validation (train only)...", flush=True)
    es, eo = read(data, "train_snapshots"), read(data, "train_outcomes")
    ss, so, sw = [read(data, "continuous_train_" + name) for name in ("snapshots", "outcomes", "windows")]
    trained = Model()
    trained.fit(es, eo, ss, so, sw)
    trained.save(out / "model.joblib")
    model = Model.load(out / "model.joblib")
    names = tuple(model.design['models']) + ('ensemble',)
    assert model.threshold == trained.threshold
    print(f"Frozen thresholds: {model.selection_}; reading test now.", flush=True)

    test_es, test_eo = read(data, "test_snapshots"), read(data, "test_outcomes")
    test_ss, test_so, test_sw, stream = [read(data, "continuous_test_" + name)
                                      for name in ("snapshots", "outcomes", "windows", "stream")]
    print("Replaying continuous test through one loaded Model...", flush=True)

    alarms, online, update_times, pipeline_times = replay(model, stream)
    event_predictions = batch_scores(model, test_es)
    stream_predictions = batch_scores(model, test_ss)

    probe_meta, probe_x = feature_table(test_es[test_es.episode_id == test_es.episode_id.iloc[0]], model.design['features'])
    np.testing.assert_allclose(predict_components(model.models, probe_x, model.design),
                               predict_components(trained.models, probe_x, trained.design), atol=1e-12)
    expected = stream_predictions.merge(online, on=["episode_id", "t_sec"], validate="one_to_one")
    assert len(expected) == len(stream_predictions) == len(online)
    np.testing.assert_allclose(expected.ensemble, expected.online_score, atol=1e-10, rtol=1e-10)
    expected_alarms = first_alarms(stream_predictions, "ensemble", model.threshold)
    pd.testing.assert_frame_equal(alarms.sort_values("episode_id").reset_index(drop=True),
                                  expected_alarms.sort_values("episode_id").reset_index(drop=True), check_dtype=False)
    alarms.to_csv(out / "warnings_test.csv", index=False)
    tables, rows = {}, []
    validation_outcomes = pd.concat([eo.assign(source="event"), so.assign(source="stream")])
    for split, predictions, outcome_set, windows in (
        ("validation", trained.validation_predictions_, validation_outcomes, trained.validation_windows_),
        ("test_event", event_predictions, test_eo.assign(source="event"), None),
        ("test_stream", stream_predictions, test_so.assign(source="stream"), test_sw)):
        answer_subset = outcome_set[outcome_set.episode_id.isin(predictions.episode_id.unique())]
        for source in answer_subset.source.unique():
            answers = answer_subset[answer_subset.source == source]
            hours = float(windows.station_hours.sum()) if source == "stream" else None
            for name in names:
                threshold = model.selection_[name]["threshold"]
                a = first_alarms(predictions[predictions.episode_id.isin(answers.episode_id)], name, threshold)
                m = metrics(answers, a, hours)
                rows.append({"split": split, "source": source, "model": name, "threshold": threshold, **m})
                if split.startswith("test"):
                    tables[(source, name)] = episode_results(answers, a)
                    if name == "ensemble":
                        tables[(source, name)].to_csv(out / ("episodes_test_" + source + ".csv"), index=False)

            for name, a in (("always_at_zero", pd.DataFrame({"episode_id": answers.episode_id, "t_sec": 0})),
                            ("never", pd.DataFrame(columns=["episode_id", "t_sec"]))):
                rows.append({"split": split, "source": source, "model": name, "threshold": None,
                             **metrics(answers, a, hours)})
    metric_frame = pd.DataFrame(rows)
    metric_frame.to_csv(out / "metrics.csv", index=False)
    trained.threshold_curves_.to_csv(out / "threshold_curves.csv", index=False)
    pd.DataFrame(trained.fold_info_).to_csv(out / "validation_folds.csv", index=False)
    fold_rows = []
    for fold, p in trained.validation_predictions_.groupby("fold"):
        a = validation_outcomes[validation_outcomes.episode_id.isin(p.episode_id)]
        for source, part in a.groupby("source"):
            for name in names:
                alarm = first_alarms(p[p.episode_id.isin(part.episode_id)], name, model.selection_[name]["threshold"])
                fold_rows.append({"fold": int(fold), "source": source, "model": name, **metrics(part, alarm)})
    pd.DataFrame(fold_rows).to_csv(out / "validation_by_fold.csv", index=False)
    figures(trained.threshold_curves_, model.selection_, tables, out)
    errors = []
    for source in ("event", "stream"):
        r = tables[(source, "ensemble")]
        for kind, mask in (("false", r.false_alarm), ("late_feasible", r.late_alarm & ~r.blind),
                           ("missed_feasible", (r.label == 1) & ~r.timely & ~r.blind),
                           ("blind", r.blind), ("timely", r.timely)):
            example = r.loc[mask].sort_values("episode_id").head(2).copy()
            example["error_type"] = kind
            example["source"] = source
            errors.append(example)
    errors = pd.concat(errors, ignore_index=True)
    errors.to_csv(out / "examples.csv", index=False)
    environment = {"python": sys.version.split()[0], "platform": platform.platform(),
                   "processor": platform.processor(), "cpu_count": os.cpu_count(),
                   "packages": {name: importlib.metadata.version(name) for name in
                                ("numpy", "pandas", "scipy", "scikit-learn", "joblib", "matplotlib", "threadpoolctl")}}
    observed_age = stream.loc[stream.message_type == 'observation', 't_sec'].to_numpy()
    eligible_times = update_times[observed_age <= model.design['max_age']]
    summary = {"design": model.design, "thresholds": model.selection_, "folds": trained.fold_info_, "environment": environment,
               "reference_validation": trained.reference_metrics_,
               "latency": {"n_observations": len(update_times), "update": latency_summary(update_times),
                           "pipeline": latency_summary(pipeline_times),
                           "eligible": latency_summary(eligible_times), "eligible_n": len(eligible_times)},
               "stream_windows": len(test_sw), "empty_test_windows": int((test_sw.gate_activations == 0).sum()),
               "stream_wall_hours": float(test_sw.duration_seconds.sum() / 3600),
               "target_counts": sorted(int(v) for v in test_sw.target_count.unique()),
               "train_episodes": len(eo) + len(so), "train_rows": len(es) + len(ss),
               "validation_station_hours": float(trained.validation_windows_.station_hours.sum()),
               "train_station_hours": float(sw.station_hours.sum()),
               "elapsed_seconds": perf_counter() - start,
               "data_sha256": {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(data.glob("*.csv"))}}
    (out / "summary.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n")
    write_report(args.report, out, summary, metric_frame, errors)
    print(metric_frame[metric_frame.model == "ensemble"].to_string(index=False), flush=True)
    print(f"Done in {summary['elapsed_seconds']:.1f} s. Report: {args.report}; artifacts: {out}", flush=True)


if __name__ == "__main__":
    main()
