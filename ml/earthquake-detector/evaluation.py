import numpy as np
import pandas as pd

from model import MODEL_NAMES, MAX_VALIDATION_FPR, predict_components, train_models

CUTOFFS = [pd.Timestamp("2019-07-05T00:00:00Z"),
           pd.Timestamp("2019-07-06T04:45:00Z"), pd.Timestamp("2019-07-07T00:00:00Z")]
EMBARGO = pd.Timedelta(minutes=5)


def prepare_training(event_snapshots, event_outcomes, stream_snapshots, stream_outcomes, windows):
    event = event_outcomes.copy()
    stream = stream_outcomes.copy()
    event["source"] = "event"
    stream["source"] = "stream"
    event["group"] = "event:" + event.sequence_group.astype(str)
    stream["group"] = "stream:" + stream.window_id.astype(str)
    event["time"] = pd.to_datetime(event.origin_utc, utc=True, format="ISO8601")
    stream["time"] = pd.to_datetime(stream.trigger_utc, utc=True, format="ISO8601")
    outcomes = pd.concat([event, stream], ignore_index=True)
    if outcomes.episode_id.duplicated().any():
        raise ValueError("Episode IDs must be unique across sources")
    snapshots = pd.concat([event_snapshots, stream_snapshots], ignore_index=True)
    counts = snapshots.groupby("episode_id").t_sec.agg(["count", "nunique", "min", "max"])
    if not ((counts["count"] == 31) & (counts["nunique"] == 31) &
            (counts["min"] == 0) & (counts["max"] == 30)).all():
        raise ValueError("Expected 31 distinct steps 0..30 per episode")
    if not set(counts.index) == set(outcomes.episode_id):
        raise ValueError("Snapshots and outcomes must have identical episode IDs")
    groups = outcomes.groupby("group").time.agg(start="min", end="max")
    for row in windows.itertuples():
        key = "stream:" + row.window_id
        if key in groups.index:
            groups.loc[key, "start"] = pd.Timestamp(row.start_utc)
            groups.loc[key, "end"] = pd.Timestamp(row.start_utc) + pd.Timedelta(seconds=row.duration_seconds)
    return snapshots, outcomes, groups


def temporal_validation(x, meta, outcomes, groups, windows, design=None):
    predictions, info, validation_windows = [], [], []
    indexed = outcomes.set_index("episode_id")
    row_groups = indexed.loc[meta.episode_id, "group"].to_numpy()
    for fold, (start, end) in enumerate(zip(CUTOFFS[:-1], CUTOFFS[1:]), 1):
        train_groups = groups.index[groups.end < start - EMBARGO]
        val_groups = groups.index[(groups.start >= start + EMBARGO) & (groups.end < end - EMBARGO)]
        train = np.isin(row_groups, train_groups)
        val = np.isin(row_groups, val_groups)
        if not train.any() or not val.any():
            raise ValueError("Insufficient data for temporal validation")
        models = (train_models(x[train], meta.loc[train], outcomes, design) if design is not None
                  else train_models(x[train], meta.loc[train], outcomes))
        p = meta.loc[val].copy()
        names = tuple(design['models']) + ('ensemble',) if design is not None else MODEL_NAMES
        p[list(names)] = (predict_components(models, x[val], design) if design is not None
                               else predict_components(models, x[val]))
        p["fold"] = fold
        predictions.append(p)
        window_start = pd.to_datetime(windows.start_utc, utc=True, format="ISO8601")
        window_end = window_start + pd.to_timedelta(windows.duration_seconds, unit="s")
        win = windows.loc[(window_start >= start + EMBARGO) & (window_end < end - EMBARGO)].copy()
        win["fold"] = fold
        validation_windows.append(win)
        train_ids, val_ids = meta.loc[train].episode_id.unique(), meta.loc[val].episode_id.unique()
        info.append({"fold": fold, "validation_start": str(start), "validation_end": str(end),
                     "training_end": str(groups.loc[train_groups, "end"].max()),
                     "train_episodes": len(train_ids), "validation_episodes": len(val_ids),
                     "train_groups": len(train_groups), "validation_groups": len(val_groups),
                     "validation_positive": int(indexed.loc[val_ids].label.sum())})
    return pd.concat(predictions, ignore_index=True), info, pd.concat(validation_windows, ignore_index=True)


def first_alarms(predictions, name, threshold):
    return (predictions.loc[predictions[name] >= threshold]
            .groupby("episode_id", as_index=False).t_sec.min())


def episode_results(outcomes, alarms):
    result = outcomes.merge(alarms.rename(columns={"t_sec": "alarm_t_sec"}), on="episode_id", how="left", validate="one_to_one")
    result["lead_s"] = result.onset_after_trigger_s - result.alarm_t_sec
    result["timely"] = (result.label == 1) & (result.lead_s >= 3)
    result["false_alarm"] = (result.label == 0) & result.alarm_t_sec.notna()
    result["late_alarm"] = (result.label == 1) & result.alarm_t_sec.notna() & ~result.timely
    result["blind"] = (result.label == 1) & (result.onset_after_trigger_s < 3)
    return result


def metrics(outcomes, alarms, station_hours=None):
    r = episode_results(outcomes, alarms)
    pos, neg = int((r.label == 1).sum()), int((r.label == 0).sum())
    timely, false, blind = int(r.timely.sum()), int(r.false_alarm.sum()), int(r.blind.sum())
    lead = r.loc[r.timely, "lead_s"]
    return {"episodes": len(r), "positive": pos, "negative": neg, "blind": blind,
            "alarms": int(r.alarm_t_sec.notna().sum()), "timely": timely,
            "late": int(r.late_alarm.sum()), "positive_without_alarm": int(((r.label == 1) & r.alarm_t_sec.isna()).sum()),
            "missed_timely": pos - timely, "false": false,
            "timely_recall": timely / pos if pos else 0,
            "feasible_recall": timely / (pos - blind) if pos > blind else 0,
            "false_episode_rate": false / neg if neg else 0,
            "timely_precision": timely / int(r.alarm_t_sec.notna().sum()) if r.alarm_t_sec.notna().any() else 0,
            "timely_f2": 5 * timely / (4 * pos + int(r.alarm_t_sec.notna().sum())) if pos or r.alarm_t_sec.notna().any() else 0,
            "lead_median_s": float(lead.median()) if len(lead) else None,
            "lead_p10_s": float(lead.quantile(.1)) if len(lead) else None,
            "station_hours": station_hours,
            "false_per_station_hour": false / station_hours if station_hours else None}


def select_thresholds(predictions, outcomes, windows, reference_metrics=None):
    selected, curves = {}, []
    answers = outcomes[outcomes.episode_id.isin(predictions.episode_id.unique())]
    names = [n for n in predictions if n not in ('episode_id', 't_sec', 'fold')]
    for name in names:
        for threshold in np.r_[np.linspace(0, .99, 100), 1.01]:
            alarms = first_alarms(predictions, name, threshold)
            row = {'model': name, 'threshold': float(threshold)}
            fold_f2, fold_fpr = [], []
            for source in ('event', 'stream'):
                part = answers[answers.source == source]
                a = alarms[alarms.episode_id.isin(part.episode_id)]
                m = metrics(part, a, float(windows.station_hours.sum()) if source == 'stream' else None)
                row.update({source + '_' + k: v for k, v in m.items()})
                for _, fold in predictions.groupby('fold'):
                    fa = part[part.episode_id.isin(fold.episode_id)]
                    fm = metrics(fa, alarms[alarms.episode_id.isin(fa.episode_id)])
                    fold_f2.append(fm['timely_f2'])
                    fold_fpr.append(fm['false_episode_rate'])
            row['macro_f2'] = float(np.mean(fold_f2))
            row['worst_f2'] = float(np.min(fold_f2))
            row['max_fold_fpr'] = float(np.max(fold_fpr))
            row['eligible'] = row['max_fold_fpr'] <= MAX_VALIDATION_FPR
            if reference_metrics is not None and name == 'ensemble':
                row['eligible'] &= (row['event_timely'] + row['stream_timely'] >= reference_metrics['timely'] and
                                    row['event_false'] + row['stream_false'] <= reference_metrics['false'])
            curves.append(row)
        candidates = [r for r in curves if r['model'] == name and r['eligible']]
        if not candidates:
            raise ValueError(f'No threshold satisfies validation constraints for {name}')
        best = max(candidates, key=lambda r: (r['macro_f2'], r['worst_f2'], r['threshold']))
        selected[name] = {k: best[k] for k in ('threshold', 'macro_f2', 'worst_f2', 'max_fold_fpr')}
    return selected, pd.DataFrame(curves)
