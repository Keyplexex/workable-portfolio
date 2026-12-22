import numpy as np
import pytest
import torch

from denoise_lab import read_audio, write_audio
from model import Model


@pytest.mark.parametrize("architecture", ["ffn", "cnn"])
def test_training_seed_and_checkpoint_preserve_predictions(tmp_path, architecture):
    t = np.arange(1600) / 16000
    audio = (0.2 * np.sin(2 * np.pi * 220 * t)).astype(np.float32)
    path = tmp_path / "clean.wav"
    write_audio(path, audio)
    config = {
        "architecture": architecture,
        "seed": 9,
        "epochs": 1,
        "n_fft": 64,
        "hop_length": 16,
        "context": 1,
        "hidden_sizes": [8],
        "cnn_channels": [2],
        "batch_size": 32,
        "segment_frames": 16,
        "noise": {"families": ["white"]},
    }
    models = []
    for initial_seed in [100, 999]:
        torch.manual_seed(initial_seed)
        model = Model()
        model.fit([path], [path], config)
        models.append(model)
    np.testing.assert_array_equal(models[0].denoise(audio), models[1].denoise(audio))
    checkpoint = tmp_path / "model.pt"
    models[0].save(checkpoint)
    restored = Model.load(checkpoint)
    np.testing.assert_array_equal(models[0].denoise(audio), restored.denoise(audio))
    np.testing.assert_array_equal(audio, read_audio(path))
    assert restored.training_metadata["best_epoch"] == 1
    assert len(restored.history["val_loss"]) == 1
    for length in [1, 127, 1600]:
        source = audio[:length].copy()
        original = source.copy()
        prediction = restored.denoise(source)
        np.testing.assert_array_equal(source, original)
        assert prediction.shape == source.shape and prediction.dtype == np.float32
        assert np.isfinite(prediction).all() and np.max(np.abs(prediction)) <= 1
