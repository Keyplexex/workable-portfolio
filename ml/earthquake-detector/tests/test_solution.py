import csv
import math
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import numpy as np
import pandas as pd
from sklearn.dummy import DummyClassifier

from evaluation import CUTOFFS, EMBARGO, first_alarms, metrics, prepare_training, temporal_validation
from features import FEATURE_COLUMNS, SpatialFeatures, feature_table
from model import Model

ROOT = Path(__file__).resolve().parents[1]


def row(age=0):
    stations = np.array([[i + 1, 2, .0001 * (i + 1), .0002, 1] for i in range(8)])
    return pd.DataFrame([np.r_[age, stations.ravel()]], columns=FEATURE_COLUMNS)


class SolutionTests(unittest.TestCase):
    def test_features_ignore_future_and_answers(self):
        data = pd.concat([row(t).assign(episode_id='a') for t in range(4)], ignore_index=True)
        changed = data.copy()
        changed.loc[changed.t_sec >= 2, 's0_rms1_g'] = 10
        changed['label'], changed['onset_after_trigger_s'] = 1, 0
        _, original = feature_table(data, 'spatial')
        _, actual = feature_table(changed, 'spatial')
        np.testing.assert_array_equal(original[:2], actual[:2])

    def test_station_order_and_missing_measurements(self):
        values = row().to_numpy()[0]
        permuted = np.r_[0, values[1:].reshape(8, 5)[::-1].ravel()]
        np.testing.assert_allclose(SpatialFeatures().update('a', values), SpatialFeatures().update('a', permuted))
        values[3:6] = [100, 100, 0]
        missing = values.copy()
        missing[3:5] = np.nan
        np.testing.assert_allclose(SpatialFeatures().update('a', values), SpatialFeatures().update('a', missing))
        missing[1:] = np.tile([np.nan, np.nan, np.nan, np.nan, 0], 8)
        self.assertTrue(np.isfinite(SpatialFeatures().update('a', missing)).all())

    def test_candidate_histories_are_separate(self):
        mixed, separate = SpatialFeatures(), SpatialFeatures()
        for age in range(4):
            values = row(age).to_numpy()[0]
            expected = separate.update('a', values)
            actual = mixed.update('a', values)
            other = values.copy()
            other[3] = 10
            mixed.update('b', other)
            np.testing.assert_array_equal(actual, expected)
        with self.assertRaises(ValueError):
            mixed.update('a', row(2).to_numpy()[0])

    def test_first_alarm_and_three_second_boundary(self):
        answers = pd.DataFrame({'episode_id': ['edge', 'blind', 'negative', 'miss'],
            'label': [1, 1, 0, 1], 'onset_after_trigger_s': [4., 2., np.nan, 10.]})
        scores = pd.DataFrame({'episode_id': ['edge', 'edge', 'blind', 'negative'],
                              't_sec': [1, 2, 0, 1], 'score': [.5, .9, .5, .8]})
        alarms = first_alarms(scores, 'score', .5)
        self.assertEqual(alarms.set_index('episode_id').loc['edge', 't_sec'], 1)
        result = metrics(answers, alarms, 10)
        self.assertEqual((result['timely'], result['false'], result['late'], result['blind']), (1, 1, 1, 1))
        self.assertAlmostEqual(result['timely_f2'], 5 / 15)
        self.assertAlmostEqual(result['false_per_station_hour'], .1)

    def test_temporal_validation_keeps_groups_and_past(self):
        eo, so, windows = [pd.read_csv(ROOT / 'data' / name) for name in
                          ('train_outcomes.csv', 'continuous_train_outcomes.csv', 'continuous_train_windows.csv')]
        def frames(answers):
            return pd.DataFrame([(cid, age) for cid in answers.episode_id for age in range(31)],
                                columns=['episode_id', 't_sec'])
        snapshots, answers, groups = prepare_training(frames(eo), eo, frames(so), so, windows)
        captured = []
        def fit(x, meta, outcomes):
            captured.append(set(meta.episode_id))
            return []
        with patch('evaluation.train_models', side_effect=fit), patch('evaluation.predict_components',
                side_effect=lambda fitted, x: np.full((len(x), 3), .5)):
            predictions, _, _ = temporal_validation(np.zeros((len(snapshots), 1)),
                snapshots[['episode_id', 't_sec']], answers, groups, windows)
        indexed = answers.set_index('episode_id')
        for index, (_, part) in enumerate(predictions.groupby('fold')):
            train_ids, valid_ids = captured[index], set(part.episode_id)
            self.assertFalse(train_ids & valid_ids)
            train_groups = set(indexed.loc[list(train_ids), 'group'])
            valid_groups = set(indexed.loc[list(valid_ids), 'group'])
            self.assertFalse(train_groups & valid_groups)
            self.assertTrue((groups.loc[list(train_groups), 'end'] < CUTOFFS[index] - EMBARGO).all())
            for group in valid_groups:
                self.assertTrue(set(answers.loc[answers.group == group, 'episode_id']).issubset(valid_ids))

    def test_save_load_reset_and_closed_window(self):
        model = Model()
        fitted = DummyClassifier(strategy='prior').fit(np.zeros((4, 167)), [0, 0, 1, 1])
        model.models, model.threshold = [fitted, fitted], .52
        model.selection_ = {'ensemble': {'threshold': .52}}
        expected = model.update('a', row())
        self.assertEqual(model.update('a', row(1)), 0)
        with self.assertRaises(ValueError):
            model.update('a', row())
        with self.assertRaises(ValueError):
            model.update('b', pd.concat([row(), row(1)]))
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'model.joblib'
            model.save(path)
            loaded = Model.load(path)
            self.assertEqual(loaded.update('a', row()), expected)
            self.assertEqual(loaded.threshold, .52)
        model.reset()
        self.assertEqual(model.update('a', row()), expected)

    def test_saved_metrics_match_raw_outcomes(self):
        def read(path):
            with path.open() as stream:
                return list(csv.DictReader(stream))
        stored = read(ROOT / 'artifacts/metrics.csv')
        for source, prefix in [('event', ''), ('stream', 'continuous_')]:
            outcomes = read(ROOT / f'data/{prefix}test_outcomes.csv')
            cases = read(ROOT / f'artifacts/episodes_test_{source}.csv')
            alarms = {r['episode_id']: float(r['alarm_t_sec']) for r in cases if r['alarm_t_sec']}
            self.assertEqual({r['episode_id'] for r in cases}, {r['episode_id'] for r in outcomes})
            positive = timely = false = late = 0
            for answer in outcomes:
                label, cid = int(float(answer['label'])), answer['episode_id']
                positive += label
                if cid not in alarms:
                    continue
                if not label:
                    false += 1
                elif alarms[cid] + 3 <= float(answer['onset_after_trigger_s']):
                    timely += 1
                else:
                    late += 1
            result = next(r for r in stored if r['split'] == f'test_{source}' and r['model'] == 'ensemble')
            self.assertEqual((int(result['timely']), int(result['false']), int(result['late'])), (timely, false, late))
            self.assertTrue(math.isclose(float(result['timely_f2']), 5 * timely / (4 * positive + len(alarms))))
            if source == 'stream':
                warnings = read(ROOT / 'artifacts/warnings_test.csv')
                self.assertEqual({r['episode_id']: float(r['t_sec']) for r in warnings}, alarms)
                hours = sum(float(r['station_hours']) for r in read(ROOT / 'data/continuous_test_windows.csv'))
                self.assertAlmostEqual(float(result['false_per_station_hour']), false / hours)


if __name__ == '__main__':
    unittest.main()
