from collections import deque

import numpy as np
import pandas as pd

FEATURE_COLUMNS = ["t_sec"] + [
    f"s{i}_{suffix}" for i in range(8)
    for suffix in ("dlat_km", "dlon_km", "rms1_g", "rms3_g", "available")
]

class CausalFeatures:

    def __init__(self):
        self.states = {}

    def update(self, candidate_id, values):
        values = np.asarray(values, dtype=float)
        t = float(values[0])
        if not np.isfinite(t) or not 0 <= t <= 30:
            raise ValueError("t_sec must be finite and between 0 and 30")
        s = values[1:].reshape(8, 5)
        available = (s[:, 4] > 0) & np.isfinite(s[:, :4]).all(axis=1)
        available &= (s[:, 2:4] >= 0).all(axis=1)
        amp = np.where(available[:, None], np.nan_to_num(s[:, 2:4]), 0.0)
        distance = np.where(available, np.hypot(s[:, 0], s[:, 1]), 0.0)
        logs = np.log10(1 + amp / 1e-6)
        n = int(available.sum())
        current = [n / 8]
        for j in range(2):
            ordered = np.sort(logs[:, j])[::-1]
            current.extend(ordered[:3])
            current.extend([logs[:, j].sum() / max(n, 1), logs[:, j].std()])
            current.extend([(amp[:, j] >= level).sum() / 8 for level in (.001, .003, .01)])
            current.append(np.log10(1 + np.sum(amp[:, j] / (1 + distance / 10)) / 1e-6))
        current.extend([np.min(distance[available]) / 100 if n else 0,
                        np.sum(distance) / max(n, 1) / 100])
        weights = amp[:, 0]
        total = weights.sum()
        if total:
            center = (np.nan_to_num(s[:, :2]) * weights[:, None]).sum(axis=0) / total
            current.extend([np.linalg.norm(center) / 100,
                            np.sum(distance * weights) / total / 100,
                            np.min(distance[weights >= .001]) / 100
                            if (weights >= .001).any() else 0])
        else:
            current.extend([0, 0, 0])
        current.extend([np.max(logs[:, 0] - logs[:, 1]),
                        np.mean(logs[:, 0] - logs[:, 1])])
        current = np.asarray(current, dtype=float)
        state = self.states.get(candidate_id)
        if state is not None and t <= state["time"]:
            raise ValueError("Candidate observations must have strictly increasing t_sec")
        if state is None:
            state = {"time": t, "peak": current.copy(), "sum": np.zeros_like(current),
                     "count": 0, "recent": deque(maxlen=4), "previous": current.copy()}
            self.states[candidate_id] = state
        delta = current - state["previous"]
        recent = state["recent"]
        slope = ((current - recent[0][1]) / max(t - recent[0][0], 1)) if recent else np.zeros_like(current)
        state["peak"] = np.maximum(state["peak"], current)
        state["sum"] += current
        state["count"] += 1
        indices = [0, 1, 4, 6, 9, 10, 13, 15, 18, 22, 23]
        features = np.r_[t / 30, current, state["peak"][indices],
                         (state["sum"] / state["count"])[indices],
                         delta[indices], slope[indices]]
        recent.append((t, current.copy()))
        state["previous"] = current
        state["time"] = t
        return features


class SpatialFeatures(CausalFeatures):

    def __init__(self):
        super().__init__()
        self.station_states = {}

    def update(self, candidate_id, values):
        aggregate = super().update(candidate_id, values)
        t = float(values[0])
        s = np.asarray(values[1:], dtype=float).reshape(8, 5)
        geo = np.nan_to_num(s[:, :2])
        distances = np.hypot(geo[:, 0], geo[:, 1])
        order = np.lexsort((geo[:, 1], geo[:, 0], distances))
        s, geo, distances = s[order], geo[order], distances[order]
        available = (s[:, 4] > 0) & np.isfinite(s[:, :4]).all(axis=1)
        available &= (s[:, 2:4] >= 0).all(axis=1)
        amp = np.where(available[:, None], np.nan_to_num(s[:, 2:4]), 0.0)
        logs = np.log10(1 + amp / 1e-6)
        state = self.station_states.get(candidate_id)
        if state is None:
            state = {'peak': np.zeros((8, 2)), 'previous': logs.copy(), 'first': np.full(8, np.nan)}
            self.station_states[candidate_id] = state
        state['peak'] = np.maximum(state['peak'], logs)
        newly_active = (amp[:, 0] >= .001) & np.isnan(state['first'])
        state['first'][newly_active] = t
        ever = np.isfinite(state['first'])
        elapsed = np.where(ever, t - state['first'], 0) / 30
        stations = np.column_stack([geo / 100, distances / 100, logs,
                                    available.astype(float), state['peak'], logs - state['previous'],
                                    ever.astype(float), elapsed])
        state['previous'] = logs.copy()
        return np.r_[aggregate, stations.ravel()]


def input_columns(kind=None):
    return FEATURE_COLUMNS


def feature_engine(kind):
    return {'aggregate': CausalFeatures, 'spatial': SpatialFeatures}[kind]()


def phase_gate_mask(x, policy, kind='spatial'):
    if kind != 'spatial':
        raise ValueError('The phase filter requires spatial features')
    stations = x[:, 71:].reshape(len(x), 8, 12)
    valid = stations[:, :, 5] > 0
    nearest = np.argmin(np.where(valid, stations[:, :, 2], np.inf), axis=1)
    rows = np.arange(len(x))
    amplitude = np.expm1(stations[rows, nearest, 3:5] * np.log(10)) * 1e-6
    fraction = amplitude[:, 0] ** 2 / (3 * amplitude[:, 1] ** 2 + 1e-20)
    return (amplitude[:, 0] >= policy['min_amplitude']) & (fraction > policy['max_fraction'])


def feature_table(snapshots, kind="aggregate"):
    ordered = snapshots.sort_values(['episode_id', 't_sec']).reset_index(drop=True)
    engine = feature_engine(kind)
    x = np.vstack([engine.update(cid, values) for cid, values in zip(
        ordered.episode_id, ordered[input_columns(kind)].to_numpy(float))])
    return ordered[['episode_id', 't_sec']], x
