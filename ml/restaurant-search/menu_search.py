import re

import numpy as np
import pandas as pd
from scipy import sparse


def tokenize(text):
    return re.findall(r"[a-z]+", text.lower())


class DishSentences:
    def __init__(self, texts):
        self.texts = texts

    def __iter__(self):
        return (tokenize(text) for text in self.texts)


class MenuSearch:
    def __init__(self, dishes, fit_tfidf, fit_word2vec, mean_vector, cosine_scores, rank_restaurants,
                 *, tfidf_threshold=0.30, word2vec_threshold=0.78):
        self.dishes = dishes.reset_index(drop=True)
        self.mean_vector = mean_vector
        self.cosine_scores = cosine_scores
        self.rank_restaurants = rank_restaurants
        self.thresholds = {"tfidf": tfidf_threshold, "word2vec": word2vec_threshold}
        self.texts = (self.dishes.dish_name + " " + self.dishes.description).tolist()
        groups = self.dishes.groupby("restaurant_id", sort=True).indices
        self.menu_row = {rid: i for i, rid in enumerate(groups)}
        menus = [" ".join(self.texts[j] for j in indices) for indices in groups.values()]
        self.vectorizer, self.tf_menus, self.tf_dishes = fit_tfidf(menus, self.texts)
        self.tf_names = self.vectorizer.transform(self.dishes.dish_name)
        self.wv = fit_word2vec(DishSentences(self.texts)).wv
        vectors = np.empty((len(self.texts), self.wv.vector_size), dtype=np.float32)
        counts = np.zeros(len(self.texts), dtype=np.int32)
        for i, text in enumerate(self.texts):
            tokens = tokenize(text)
            vectors[i] = mean_vector(tokens, self.wv)
            counts[i] = sum(t in self.wv for t in tokens)
        self.w2v_dishes = vectors
        unique_names = self.dishes.dish_name.unique()
        name_vectors = np.stack([mean_vector(tokenize(name), self.wv) for name in unique_names])
        self.w2v_names = name_vectors[pd.Index(unique_names).get_indexer(self.dishes.dish_name)]
        self.w2v_menus = np.zeros((len(groups), self.wv.vector_size), dtype=np.float32)
        for i, indices in enumerate(groups.values()):
            weights = counts[indices]
            if weights.sum():
                self.w2v_menus[i] = np.average(vectors[indices], axis=0, weights=weights)

    def recommend(self, query, city, method, k=3, restaurant_ids=None):
        if restaurant_ids is None:
            subset = self.dishes.loc[self.dishes.city.eq(city)]
        else:
            subset = self.dishes.loc[self.dishes.restaurant_id.isin(restaurant_ids)]
        order = [query] if isinstance(query, str) else list(query)
        if subset.empty or not order:
            return []
        restaurants = subset.restaurant_id.unique()
        menu_idx = [self.menu_row[rid] for rid in restaurants]
        if method == "tfidf":
            menus, dishes, names = self.tf_menus, self.tf_dishes, self.tf_names
        elif method == "word2vec":
            menus, dishes, names = self.w2v_menus, self.w2v_dishes, self.w2v_names
        else:
            raise ValueError(f"Unknown method: {method}")
        menu_vectors, dish_vectors = menus[menu_idx], dishes[subset.index]
        name_vectors = names[subset.index]
        frames = []
        for index, item in enumerate(order):
            if method == "tfidf":
                q = self.vectorizer.transform([item])
            else:
                q = np.asarray(self.mean_vector(tokenize(item), self.wv)).reshape(1, -1)
            frame = subset[["city", "restaurant_id", "dish_id"]].copy()
            frame["item_index"] = index
            scores = self.cosine_scores(menu_vectors, q)
            frame["menu_score"] = frame.restaurant_id.map(dict(zip(restaurants, scores)))
            frame["dish_score"] = np.maximum(self.cosine_scores(dish_vectors, q),
                                             self.cosine_scores(name_vectors, q))
            frame["matched"] = frame.dish_score.ge(self.thresholds[method])
            frames.append(frame)
        return self.rank_restaurants(pd.concat(frames, ignore_index=True), city, k)

    def display(self, pairs, order):
        order = [order] if isinstance(order, str) else list(order)
        dishes = self.dishes.set_index("dish_id")
        venues = self.dishes.drop_duplicates("restaurant_id").set_index("restaurant_id").restaurant_name
        rows = []
        for rid, ids in pairs:
            row = [venues[rid]]
            cents = 0
            for did in ids:
                if did is None:
                    row.append("Не найдено")
                else:
                    price = dishes.at[did, "price"]
                    cents += round(price * 100)
                    row.append(f"{dishes.at[did, 'dish_name']} · ${price:.2f}")
            rows.append([*row, f"${cents / 100:.2f}"])
        return pd.DataFrame(rows, columns=["Ресторан", *order, "За найденные позиции"])


def answer_queries(recommend, queries):
    return {
        q["id"]: {
            method: [[rid.item() if isinstance(rid, np.generic) else rid,
                      [v.item() if isinstance(v, np.generic) else v for v in dishes]]
                     for rid, dishes in recommend(
                q["query"], q["city"], method, k=q["k"],
                restaurant_ids=q["restaurant_ids"]
            )]
            for method in ("tfidf", "word2vec")
        }
        for q in queries
    }


def answer_cosine_probes(cosine_scores, probes):
    outputs = {}
    for probe in probes:
        convert = sparse.csr_matrix if probe["sparse"] else np.asarray
        values = cosine_scores(convert(probe["rows"], dtype=np.float64),
                               convert([probe["query"]], dtype=np.float64))
        outputs[probe["id"]] = np.asarray(values).tolist()
    return outputs
