import numpy as np


class NoiseGenerator:
    def __init__(self, config: dict | None = None):
        self.config = dict(config or {})

    def generate(self, num_samples: int, sample_rate: int, rng: np.random.Generator) -> np.ndarray:
        if num_samples <= 0 or sample_rate <= 0:
            raise ValueError("num_samples и sample_rate должны быть положительными")
        if not isinstance(rng, np.random.Generator):
            raise TypeError("rng должен быть экземпляром numpy.random.Generator")

        families = self.config.get("families", ["white", "hum", "impulsive"])
        if isinstance(families, str):
            families = [families]
        if not families:
            raise ValueError("Список семейств шумов не может быть пустым")

        weights = np.asarray(self.config.get("weights", np.ones(len(families))), dtype=np.float64)
        if (
            weights.shape != (len(families),)
            or not np.isfinite(weights).all()
            or np.any(weights < 0)
        ):
            raise ValueError("weights должны быть неотрицательными конечными числами")
        if weights.sum() <= 0:
            raise ValueError("Хотя бы один вес семейства должен быть положительным")
        family = str(rng.choice(families, p=weights / weights.sum()))

        if family == "white":
            noise = rng.normal(size=num_samples)
        elif family == "hum":
            noise = self._hum(num_samples, sample_rate, rng)
        elif family == "impulsive":
            noise = self._impulsive(num_samples, sample_rate, rng)
        elif family == "pink":
            noise = self._pink(num_samples, rng)
        else:
            raise ValueError(f"Неизвестное семейство шума: {family}")

        noise = np.asarray(noise, dtype=np.float32)
        if num_samples > 1:
            noise -= np.mean(noise, dtype=np.float64)
        rms = float(np.sqrt(np.mean(noise.astype(np.float64) ** 2)))
        if not np.isfinite(noise).all() or rms < 1e-8:
            raise ValueError(f"Семейство {family} сгенерировало некорректный шум")
        return (noise / rms).astype(np.float32)

    def _hum(self, num_samples: int, sample_rate: int, rng: np.random.Generator) -> np.ndarray:
        base_values = self.config.get("hum_frequencies", [50.0, 60.0])
        base = float(rng.choice(base_values))
        harmonics = int(self.config.get("hum_harmonics", 4))
        if base <= 0 or harmonics <= 0:
            raise ValueError("Параметры hum должны быть положительными")
        t = np.arange(num_samples, dtype=np.float64) / sample_rate
        phase = rng.uniform(0.0, 2.0 * np.pi, size=harmonics)
        amplitudes = 1.0 / np.arange(1, harmonics + 1, dtype=np.float64)
        noise = sum(
            amplitude * np.sin(2.0 * np.pi * base * index * t + offset)
            for index, (amplitude, offset) in enumerate(zip(amplitudes, phase, strict=True), 1)
        )
        modulation_hz = rng.uniform(0.1, 0.8)
        modulation = 0.75 + 0.25 * np.sin(
            2.0 * np.pi * modulation_hz * t + rng.uniform(0, 2 * np.pi)
        )
        background = float(self.config.get("hum_background", 0.03)) * rng.normal(size=num_samples)
        return noise * modulation + background

    def _impulsive(
        self, num_samples: int, sample_rate: int, rng: np.random.Generator
    ) -> np.ndarray:
        rate = float(self.config.get("impulse_rate_hz", 8.0))
        width_ms = self.config.get("impulse_width_ms", [0.2, 3.0])
        if rate <= 0 or len(width_ms) != 2 or not 0 < float(width_ms[0]) <= float(width_ms[1]):
            raise ValueError("Некорректные параметры impulsive")
        noise = 0.02 * rng.normal(size=num_samples)
        count = max(1, int(rng.poisson(rate * num_samples / sample_rate)))
        positions = rng.integers(0, num_samples, size=count)
        for position in positions:
            width = max(1, int(rng.uniform(*map(float, width_ms)) * sample_rate / 1000.0))
            end = min(num_samples, int(position) + width)
            decay = np.exp(-np.linspace(0.0, 6.0, end - int(position)))
            noise[int(position) : end] += rng.choice([-1.0, 1.0]) * rng.uniform(0.5, 1.5) * decay
        return noise

    def _pink(self, num_samples: int, rng: np.random.Generator) -> np.ndarray:
        white = rng.normal(size=num_samples)
        spectrum = np.fft.rfft(white)
        frequencies = np.arange(len(spectrum), dtype=np.float64)
        scale = np.ones_like(frequencies)
        scale[1:] = 1.0 / np.sqrt(frequencies[1:])
        spectrum *= scale
        return np.fft.irfft(spectrum, n=num_samples)
