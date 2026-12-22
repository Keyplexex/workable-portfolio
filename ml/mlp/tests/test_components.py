
import numpy as np
from model import Linear, ReLU, Sigmoid, BinaryCrossEntropy, SGD


def test_relu_forward_backward():
    x = np.array([[-2.0, 0.0, 3.0]])
    layer = ReLU()
    np.testing.assert_allclose(layer.forward(x), [[0.0, 0.0, 3.0]])
    np.testing.assert_allclose(layer.backward(np.ones_like(x)), [[0.0, 0.0, 1.0]])


def test_sigmoid_forward_backward():
    act = Sigmoid()
    y = act.forward(np.array([[0.0, 1.0]]))
    np.testing.assert_allclose(y[0, 0], 0.5)
    np.testing.assert_allclose(act.backward(np.ones_like(y)), y * (1 - y))


def test_linear_forward_backward():
    layer = Linear(2, 1)
    layer.W = np.array([[2.0], [3.0]])
    layer.b = np.array([4.0])
    x = np.array([[1.0, 2.0], [3.0, 4.0]])
    np.testing.assert_allclose(layer.forward(x), [[12.0], [22.0]])
    dx = layer.backward(np.array([[1.0], [2.0]]))
    np.testing.assert_allclose(layer.grad_W, [[7.0], [10.0]])
    np.testing.assert_allclose(layer.grad_b, [3.0])
    np.testing.assert_allclose(dx, [[2.0, 3.0], [4.0, 6.0]])


def test_bce_gradient():
    loss = BinaryCrossEntropy()
    pred = np.array([[0.8], [0.4]])
    target = np.array([[1.0], [0.0]])
    expected = -np.mean(target * np.log(pred) + (1 - target) * np.log(1 - pred))
    np.testing.assert_allclose(loss.forward(pred, target), expected)
    expected_grad = (-(target / pred) + (1 - target) / (1 - pred)) / len(pred)
    np.testing.assert_allclose(loss.backward(), expected_grad)


def test_sgd_step():
    layer = Linear(2, 1)
    layer.W = np.array([[1.0], [2.0]])
    layer.b = np.array([3.0])
    layer.grad_W = np.array([[2.0], [-1.0]])
    layer.grad_b = np.array([4.0])
    SGD([layer], learning_rate=0.1).step()
    np.testing.assert_allclose(layer.W, [[0.8], [2.1]])
    np.testing.assert_allclose(layer.b, [2.6])


def test_initialization_zeros_and_bias():
    layer = Linear(7, 11, init="zeros", seed=42)
    assert layer.W.shape == (7, 11)
    assert layer.b.shape == (11,)
    np.testing.assert_array_equal(layer.W, 0)
    np.testing.assert_array_equal(layer.b, 0)


def test_initialization_reproducible():
    for method in ("normal", "xavier", "he"):
        a = Linear(16, 32, init=method, seed=17)
        b = Linear(16, 32, init=method, seed=17)
        np.testing.assert_array_equal(a.W, b.W)
        np.testing.assert_array_equal(a.b, b.b)


def test_initialization_statistical_scale():
    fan_in, fan_out = 400, 600
    for method, variance in (
        ("normal", 1.0),
        ("xavier", 2.0 / (fan_in + fan_out)),
        ("he", 2.0 / fan_in),
    ):
        layer = Linear(fan_in, fan_out, init=method, seed=123)
        assert layer.W.shape == (fan_in, fan_out)
        np.testing.assert_array_equal(layer.b, 0)
        assert np.isfinite(layer.W).all()
        assert abs(float(layer.W.var()) / variance - 1) < 0.05


def test_invalid_initialization():
    import pytest

    with pytest.raises(ValueError):
        Linear(2, 3, init="unknown")
