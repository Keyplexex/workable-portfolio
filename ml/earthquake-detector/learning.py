import numpy as np
from sklearn.ensemble import HistGradientBoostingClassifier, RandomForestClassifier
from sklearn.linear_model import LogisticRegression
from sklearn.pipeline import make_pipeline
from sklearn.preprocessing import StandardScaler
from threadpoolctl import threadpool_limits


def labels_and_weights(meta, outcomes, target, weighting='episode', max_age=30):
    answers = outcomes.set_index('episode_id').loc[meta.episode_id]
    positive = answers.label.to_numpy() == 1
    timely = meta.t_sec.to_numpy() <= answers.onset_after_trigger_s.to_numpy() - 3
    mask = (~positive | timely) if target == 'censored' else np.ones(len(meta), dtype=bool)
    mask &= meta.t_sec.to_numpy() <= max_age
    y = ((positive & timely) if target == 'opportunity' else positive)[mask].astype(int)
    if len(np.unique(y)) != 2:
        raise ValueError('Both target classes are needed')
    retained = meta.loc[mask]
    counts = retained.episode_id.value_counts()
    weights = 1 / retained.episode_id.map(counts).to_numpy()
    if weighting == 'group':
        row_groups = answers['group'].to_numpy()[mask]
        ids = retained.assign(group=row_groups).drop_duplicates('episode_id')
        group_counts = ids.groupby('group').size()
        weights /= group_counts.loc[row_groups].to_numpy()
    elif weighting != 'episode':
        raise ValueError('Unknown weighting')
    for cls in (0, 1):
        weights[y == cls] /= weights[y == cls].sum()
    weights *= len(weights) / 2
    return mask, y, weights


def estimator(name):
    if name == 'logistic':
        return make_pipeline(StandardScaler(), LogisticRegression(C=.1, max_iter=1500, random_state=42))
    if name == 'boosting':
        return HistGradientBoostingClassifier(max_iter=120, max_leaf_nodes=15,
            learning_rate=.07, min_samples_leaf=40, l2_regularization=5,
            early_stopping=False, random_state=42)
    if name == 'forest':
        return RandomForestClassifier(n_estimators=120, max_depth=10, min_samples_leaf=12,
            max_features=.7, n_jobs=1, random_state=42)
    raise ValueError('Unknown estimator')


def fit_models(x, meta, outcomes, target, weighting='episode', max_age=30,
               names=('logistic', 'boosting', 'forest'), parameters=None):
    mask, y, weights = labels_and_weights(meta, outcomes, target, weighting, max_age)
    models = {name: estimator(name) for name in names}
    for name, overrides in (parameters or {}).items():
        models[name].set_params(**overrides)
    with threadpool_limits(limits=1):
        for name, model in models.items():
            kw = {'logisticregression__sample_weight': weights} if name == 'logistic' else {'sample_weight': weights}
            model.fit(x[mask], y, **kw)
    return models
