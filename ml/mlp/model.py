import numpy as np


class Linear:
    """X: (N, in_features) -> (N, out_features).

    Публичные атрибуты: W, b; после backward: grad_W, grad_b.
    init: "zeros", "normal", "xavier", "he"; seed: int | None.
    """

    def __init__(
        self,
        in_features: int,
        out_features: int,
        init: str = "he",
        seed: int = 42,
    ) -> None:
        if in_features <= 0 or out_features <= 0:
            raise ValueError("in_features and out_features must be positive")

        rng = np.random.default_rng(seed)
        shape = (in_features, out_features)

        if init == "zeros":
            self.W = np.zeros(shape, dtype=float)
        elif init == "normal":
            self.W = rng.normal(0.0, 1.0, size=shape)
        elif init == "xavier":
            std = np.sqrt(2.0 / (in_features + out_features))
            self.W = rng.normal(0.0, std, size=shape)
        elif init == "he":
            std = np.sqrt(2.0 / in_features)
            self.W = rng.normal(0.0, std, size=shape)
        else:
            raise ValueError(f"Unknown initialization: {init!r}")

        self.b = np.zeros(out_features, dtype=float)
        self.grad_W = np.zeros_like(self.W)
        self.grad_b = np.zeros_like(self.b)
        self._input = None

    def forward(self, X: np.ndarray) -> np.ndarray:
        X = np.asarray(X)
        if X.ndim != 2 or X.shape[1] != self.W.shape[0]:
            raise ValueError(
                f"Expected X with shape (N, {self.W.shape[0]}), got {X.shape}"
            )
        self._input = X
        return np.dot(X, self.W) + self.b

    def backward(self, grad_output: np.ndarray) -> np.ndarray:
        if self._input is None:
            raise RuntimeError("forward must be called before backward")

        grad_output = np.asarray(grad_output)
        expected_shape = (self._input.shape[0], self.W.shape[1])
        if grad_output.shape != expected_shape:
            raise ValueError(
                f"Expected grad_output with shape {expected_shape}, "
                f"got {grad_output.shape}"
            )

        self.grad_W = np.dot(self._input.T, grad_output)
        self.grad_b = grad_output.sum(axis=0)
        return np.dot(grad_output, self.W.T)


class ReLU:
    def forward(self, X: np.ndarray) -> np.ndarray:
        X = np.asarray(X)
        self._positive_mask = X > 0
        return np.maximum(X, 0)

    def backward(self, grad_output: np.ndarray) -> np.ndarray:
        if not hasattr(self, "_positive_mask"):
            raise RuntimeError("forward must be called before backward")
        grad_output = np.asarray(grad_output)
        if grad_output.shape != self._positive_mask.shape:
            raise ValueError(
                f"Expected grad_output with shape {self._positive_mask.shape}, "
                f"got {grad_output.shape}"
            )
        return grad_output * self._positive_mask


class Sigmoid:
    def forward(self, X: np.ndarray) -> np.ndarray:
        X = np.asarray(X, dtype=float)
        output = np.empty_like(X)
        positive = X >= 0
        output[positive] = 1.0 / (1.0 + np.exp(-X[positive]))
        exp_x = np.exp(X[~positive])
        output[~positive] = exp_x / (1.0 + exp_x)
        self._output = output
        return output

    def backward(self, grad_output: np.ndarray) -> np.ndarray:
        if not hasattr(self, "_output"):
            raise RuntimeError("forward must be called before backward")
        grad_output = np.asarray(grad_output)
        if grad_output.shape != self._output.shape:
            raise ValueError(
                f"Expected grad_output with shape {self._output.shape}, "
                f"got {grad_output.shape}"
            )
        return grad_output * self._output * (1.0 - self._output)


class BinaryCrossEntropy:
    """Принимает y_pred и y_true формы (N, 1); возвращает mean BCE.

    backward() возвращает градиент по вероятностям y_pred формы (N, 1).
    """

    def forward(self, y_pred: np.ndarray, y_true: np.ndarray) -> float:
        y_pred = np.asarray(y_pred, dtype=float)
        y_true = np.asarray(y_true, dtype=float)
        if y_pred.ndim != 2 or y_pred.shape[1] != 1:
            raise ValueError(f"y_pred must have shape (N, 1), got {y_pred.shape}")
        if y_true.shape != y_pred.shape:
            raise ValueError(
                f"y_true must have the same shape as y_pred, got {y_true.shape}"
            )
        if y_pred.shape[0] == 0:
            raise ValueError("BCE requires at least one sample")
        if not np.all((y_true == 0) | (y_true == 1)):
            raise ValueError("y_true must contain only 0 and 1")
        if not np.all((y_pred >= 0) & (y_pred <= 1)):
            raise ValueError("y_pred must contain probabilities in [0, 1]")

        eps = 1e-12
        self._y_pred = np.clip(y_pred, eps, 1.0 - eps)
        self._y_true = y_true
        loss = -np.mean(
            y_true * np.log(self._y_pred)
            + (1.0 - y_true) * np.log(1.0 - self._y_pred)
        )
        return float(loss)

    def backward(self) -> np.ndarray:
        if not hasattr(self, "_y_pred"):
            raise RuntimeError("forward must be called before backward")
        n_samples = self._y_pred.shape[0]
        return (
            -self._y_true / self._y_pred
            + (1.0 - self._y_true) / (1.0 - self._y_pred)
        ) / n_samples


class SGD:
    """Обновляет W и b переданных Linear-слоёв по их текущим градиентам."""

    def __init__(
        self,
        layers: list[Linear],
        learning_rate: float,
    ) -> None:
        if learning_rate <= 0:
            raise ValueError("learning_rate must be positive")
        self.layers = list(layers)
        self.learning_rate = learning_rate

    def step(self) -> None:
        for layer in self.layers:
            layer.W -= self.learning_rate * layer.grad_W
            layer.b -= self.learning_rate * layer.grad_b
