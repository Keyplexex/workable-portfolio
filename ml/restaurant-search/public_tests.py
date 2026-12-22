import numpy as np
import pandas as pd
from gensim.models import KeyedVectors
from scipy import sparse


def check_tfidf(fit_tfidf):
    vec, menu_matrix, dish_matrix = fit_tfidf(
        ["tomato basil pizza", "tomato soup"], ["basil pizza", "tomato soup", "dumplings"]
    )
    assert menu_matrix.shape == (2, len(vec.vocabulary_))
    assert dish_matrix.shape == (3, menu_matrix.shape[1])
    assert "dumplings" not in vec.vocabulary_
    assert vec.idf_[vec.vocabulary_["basil"]] > vec.idf_[vec.vocabulary_["tomato"]]


def check_mean(mean_vector):
    tiny = KeyedVectors(vector_size=2)
    tiny.add_vectors(["rice", "fish"], np.array([[1., 0.], [0., 1.]], dtype="float32"))
    np.testing.assert_allclose(mean_vector(["rice", "fish", "rice", "unknown"], tiny), [2/3, 1/3])
    np.testing.assert_allclose(mean_vector(["unknown"], tiny), [0., 0.])


def check_cosine(cosine_scores):
    for convert in (np.asarray, sparse.csr_matrix):
        x = convert([[3., 4.], [0., 2.], [-3., -4.], [0., 0.]])
        s = cosine_scores(x, convert([[6., 8.]]))
        assert np.shape(s) == (4,)
        np.testing.assert_allclose(s, [1., .8, -1., 0.], atol=1e-6)
        np.testing.assert_allclose(cosine_scores(x, convert([[0., 0.]])), np.zeros(4))


def check_ranking(rank_restaurants):
    rows = []
    for rid, city, scores in [
        (10, "Austin", [.60, .60, .60]), (20, "Austin", [.61, .61, .10]),
        (30, "Austin", [.80, .10, .80]), (40, "Austin", [.10, .95, .95]),
        (50, "Austin", [1.0, .10, .10]), (60, "Austin", [.10, .10, .10]),
        (70, "Seattle", [1.0, 1.0, 1.0]), (80, "Austin", [.55, .55, .10]),
    ]:
        for i, score in enumerate(scores):
            rows.append((city, rid, 10 * rid + i, i, .50, score, score >= .5, 5.00))
    rows.append(("Austin", 10, 999, 0, .50, .51, True, 2.00))
    toy = pd.DataFrame(rows, columns=["city", "restaurant_id", "dish_id", "item_index",
                                      "menu_score", "dish_score", "matched", "price"])
    expected = [(10, [100, 101, 102]), (20, [200, 201, None]), (80, [800, 801, None]),
                (30, [300, None, 302]), (40, [None, 401, 402]), (50, [500, None, None])]
    def check_top(frame, city, k, wanted):
        actual = [(rid, list(ids)) for rid, ids in rank_restaurants(frame, city, k=k)]
        assert actual == wanted, (actual, wanted)

    check_top(toy, "Austin", 10, expected)
    check_top(toy, "Austin", 3, expected[:3])
    check_top(toy, "Portland", 3, [])
    check_top(toy.assign(matched=False), "Austin", 3, [])
    changed = toy.copy()
    changed.loc[changed.restaurant_id == 80, "menu_score"] = 1.0
    check_top(changed, "Austin", 3, [expected[0], expected[2], expected[1]])
    cheaper = toy.copy()
    cheaper.loc[cheaper.restaurant_id == 80, "price"] = 4.99
    cheaper.loc[cheaper.restaurant_id == 40, "price"] = .01
    check_top(cheaper, "Austin", 10, expected)
    four = pd.DataFrame([
        ("Austin", 1, 10, 0, .5, .6, True, 8.), ("Austin", 1, 13, 3, .5, .6, True, 8.),
        ("Austin", 2, 21, 1, .9, .9, True, 1.), ("Austin", 2, 22, 2, .9, .9, True, 1.),
    ], columns=toy.columns)
    check_top(four, "Austin", 3, [(1, [10, None, None, 13]), (2, [None, 21, 22, None])])
