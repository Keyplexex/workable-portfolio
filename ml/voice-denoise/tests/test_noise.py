import numpy as np
import pytest

from noise import NoiseGenerator


@pytest.mark.parametrize("family", ["white", "hum", "impulsive", "pink"])
@pytest.mark.parametrize("length", [1, 2, 1000, 16000])
def test_noise_contract_uses_only_supplied_rng(family, length):
    generator = NoiseGenerator({"families": [family]})
    np.random.seed(1)
    first = generator.generate(length, 16000, np.random.default_rng(123))
    np.random.seed(999)
    second = generator.generate(length, 16000, np.random.default_rng(123))
    np.testing.assert_array_equal(first, second)
    assert first.shape == (length,)
    assert first.dtype == np.float32
    assert np.isfinite(first).all()
    assert np.mean(first.astype(np.float64) ** 2) > 1e-16
