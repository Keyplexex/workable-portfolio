from __future__ import annotations

import copy
import json
import time
from pathlib import Path

import numpy as np
import torch
from torch import nn
from torch.nn import functional as F
from torch.utils.data import DataLoader, Dataset

from denoise_lab import (
    SAMPLE_RATE,
    STFTConfig,
    frame_context,
    istft,
    mix_at_snr,
    read_audio,
    read_manifest,
    resolve_audio,
    stft,
)
from noise import NoiseGenerator


class CleanAudioDataset(Dataset):
    def __init__(self, paths: list[Path]):
        self.paths = paths

    def __len__(self) -> int:
        return len(self.paths)

    def __getitem__(self, index: int) -> tuple[int, np.ndarray]:
        return index, read_audio(self.paths[index])


class _FFN(nn.Module):
    def __init__(self, frequencies: int, context: int, hidden_sizes: list[int], dropout: float):
        super().__init__()
        sizes = [frequencies * (2 * context + 1), *hidden_sizes, frequencies]
        layers: list[nn.Module] = []
        for input_size, output_size in zip(sizes[:-2], sizes[1:-1], strict=True):
            layers.extend([nn.Linear(input_size, output_size), nn.ReLU()])
            if dropout:
                layers.append(nn.Dropout(dropout))
        layers.extend([nn.Linear(sizes[-2], sizes[-1]), nn.Sigmoid()])
        self.network = nn.Sequential(*layers)

    def forward(self, features: torch.Tensor) -> torch.Tensor:
        return self.network(features)


class _CNN(nn.Module):
    def __init__(self, channels: list[int], kernel_size: int, dropout: float):
        super().__init__()
        if kernel_size <= 0 or kernel_size % 2 == 0:
            raise ValueError("cnn_kernel_size должен быть положительным нечётным")
        layers: list[nn.Module] = []
        input_channels = 1
        for output_channels in channels:
            layers.extend(
                [
                    nn.Conv2d(
                        input_channels, output_channels, kernel_size, padding=kernel_size // 2
                    ),
                    nn.ReLU(),
                ]
            )
            if dropout:
                layers.append(nn.Dropout2d(dropout))
            input_channels = output_channels
        layers.extend(
            [nn.Conv2d(input_channels, 1, kernel_size, padding=kernel_size // 2), nn.Sigmoid()]
        )
        self.network = nn.Sequential(*layers)

    def forward(self, features: torch.Tensor) -> torch.Tensor:
        return self.network(features)


class Model:
    def __init__(self) -> None:
        self.network: nn.Module | None = None
        self.architecture = "ffn"
        self.stft_config = STFTConfig()
        self.context = 2
        self.hidden_sizes = [256, 128]
        self.cnn_channels = [8, 16, 8]
        self.cnn_kernel_size = 3
        self.dropout = 0.0
        self.history: dict[str, list[float]] = {"train_loss": [], "val_loss": []}
        self.config: dict = {}
        self.training_metadata: dict = {}

    @property
    def parameter_count(self) -> int:
        return 0 if self.network is None else sum(p.numel() for p in self.network.parameters())

    def _build_network(self) -> nn.Module:
        frequencies = self.stft_config.n_fft // 2 + 1
        if self.architecture == "ffn":
            return _FFN(frequencies, self.context, self.hidden_sizes, self.dropout)
        if self.architecture == "cnn":
            return _CNN(self.cnn_channels, self.cnn_kernel_size, self.dropout)
        raise ValueError("architecture должна быть 'ffn' или 'cnn'")

    def _configure(self, config: dict) -> None:
        self.config = copy.deepcopy(config)
        self.architecture = str(config.get("architecture", "ffn")).lower()
        self.stft_config = STFTConfig(
            n_fft=int(config.get("n_fft", 512)), hop_length=int(config.get("hop_length", 128))
        )
        self.context = int(config.get("context", 2))
        self.hidden_sizes = [int(v) for v in config.get("hidden_sizes", [256, 128])]
        self.cnn_channels = [int(v) for v in config.get("cnn_channels", [8, 16, 8])]
        self.cnn_kernel_size = int(config.get("cnn_kernel_size", 3))
        self.dropout = float(config.get("dropout", 0.0))
        if self.context < 0 or not self.hidden_sizes or not self.cnn_channels:
            raise ValueError("Размеры сети и context должны быть корректными")
        if any(v <= 0 for v in self.hidden_sizes + self.cnn_channels):
            raise ValueError("Размеры скрытых слоёв должны быть положительными")
        if not 0 <= self.dropout < 1:
            raise ValueError("dropout должен находиться в [0, 1)")
        self.network = self._build_network()

    def _features_and_target(
        self, noisy: np.ndarray, clean: np.ndarray
    ) -> tuple[torch.Tensor, torch.Tensor]:
        noisy_spectrum = stft(torch.from_numpy(noisy), self.stft_config)
        clean_spectrum = stft(torch.from_numpy(clean), self.stft_config)
        noisy_magnitude = noisy_spectrum.abs()
        features = torch.log1p(noisy_magnitude)
        target = (clean_spectrum.abs() / noisy_magnitude.clamp_min(1e-5)).clamp(0.0, 1.0)
        return features, target

    def _loss_for_pair(
        self,
        noisy: np.ndarray,
        clean: np.ndarray,
        criterion: nn.Module,
        device: torch.device,
    ) -> torch.Tensor:
        if self.network is None:
            raise RuntimeError("Сеть не инициализирована")
        features, target = self._features_and_target(noisy, clean)
        if self.architecture == "ffn":
            prediction = self.network(
                frame_context(features, self.context, self.context).to(device)
            )
        else:
            prediction = self.network(features[None, None].to(device))[0, 0]
        return criterion(prediction, target.to(device))

    def _train_pair(
        self,
        noisy: np.ndarray,
        clean: np.ndarray,
        optimizer: torch.optim.Optimizer,
        criterion: nn.Module,
        device: torch.device,
        batch_size: int,
        segment_frames: int,
        generator: torch.Generator,
    ) -> list[float]:
        if self.network is None:
            raise RuntimeError("Сеть не инициализирована")
        features, target = self._features_and_target(noisy, clean)
        losses: list[float] = []
        if self.architecture == "ffn":
            inputs = frame_context(features, self.context, self.context)
            order = torch.randperm(len(inputs), generator=generator)
            for indices in order.split(batch_size):
                prediction = self.network(inputs[indices].to(device))
                loss = criterion(prediction, target[indices].to(device))
                optimizer.zero_grad(set_to_none=True)
                loss.backward()
                optimizer.step()
                losses.append(float(loss.detach().cpu()))
            return losses

        frame_count, frequencies = features.shape
        padded_count = max(
            segment_frames,
            ((frame_count + segment_frames - 1) // segment_frames) * segment_frames,
        )
        padding = padded_count - frame_count
        inputs = F.pad(features.T[None], (0, padding), mode="replicate").squeeze(0).T
        targets = F.pad(target.T[None], (0, padding), mode="replicate").squeeze(0).T
        inputs = inputs.reshape(-1, segment_frames, frequencies)
        targets = targets.reshape(-1, segment_frames, frequencies)
        order = torch.randperm(len(inputs), generator=generator)
        cnn_batch_size = max(1, int(self.config.get("cnn_batch_size", min(batch_size, 8))))
        for indices in order.split(cnn_batch_size):
            prediction = self.network(inputs[indices, None].to(device))[:, 0]
            loss = criterion(prediction, targets[indices].to(device))
            optimizer.zero_grad(set_to_none=True)
            loss.backward()
            optimizer.step()
            losses.append(float(loss.detach().cpu()))
        return losses

    def _validation_pairs(
        self,
        val_files: list[Path],
        noise_generator: NoiseGenerator,
        snr_range: tuple[float, float],
        seed: int,
    ) -> list[tuple[np.ndarray, np.ndarray]]:
        manifest_value = self.config.get("validation_manifest") or self.config.get(
            "val_pairs_manifest"
        )
        if manifest_value:
            manifest = Path(manifest_value)
            rows = read_manifest(manifest)
            return [
                (
                    read_audio(resolve_audio(manifest, row, "noisy")),
                    read_audio(resolve_audio(manifest, row, "clean")),
                )
                for row in rows
            ]
        pairs = []
        seeds = np.random.SeedSequence(seed).spawn(len(val_files))
        for path, child_seed in zip(val_files, seeds, strict=True):
            clean = read_audio(path)
            rng = np.random.default_rng(child_seed)
            noise = noise_generator.generate(len(clean), SAMPLE_RATE, rng)
            noisy, target, _ = mix_at_snr(clean, noise, float(rng.uniform(*snr_range)))
            pairs.append((noisy, target))
        return pairs

    def fit(self, train_files: list[Path], val_files: list[Path], config: dict) -> None:
        if not train_files or not val_files:
            raise ValueError("Для обучения нужны непустые train_files и val_files")
        seed = int(config.get("seed", 42))
        torch.manual_seed(seed)
        torch.set_num_threads(int(config.get("torch_threads", 2)))
        self._configure(config)
        if self.network is None:
            raise RuntimeError("Сеть не инициализирована")

        torch_generator = torch.Generator().manual_seed(seed)
        loader_generator = torch.Generator().manual_seed(seed)
        loader = DataLoader(
            CleanAudioDataset(train_files),
            batch_size=None,
            shuffle=True,
            generator=loader_generator,
            num_workers=0,
        )
        device_name = str(config.get("device", "cpu"))
        if device_name == "mps" and not torch.backends.mps.is_available():
            device_name = "cpu"
        device = torch.device(device_name)
        self.network.to(device)

        learning_rate = float(config.get("learning_rate", 1e-3))
        weight_decay = float(config.get("weight_decay", 0.0))
        optimizer_name = str(config.get("optimizer", "adam")).lower()
        if optimizer_name == "adam":
            optimizer = torch.optim.Adam(
                self.network.parameters(), lr=learning_rate, weight_decay=weight_decay
            )
        elif optimizer_name == "adamw":
            optimizer = torch.optim.AdamW(
                self.network.parameters(), lr=learning_rate, weight_decay=weight_decay
            )
        elif optimizer_name == "sgd":
            optimizer = torch.optim.SGD(
                self.network.parameters(),
                lr=learning_rate,
                momentum=float(config.get("momentum", 0.9)),
                weight_decay=weight_decay,
            )
        else:
            raise ValueError("optimizer должен быть adam, adamw или sgd")
        loss_name = str(config.get("loss", "mse")).lower()
        criterion: nn.Module = nn.L1Loss() if loss_name == "l1" else nn.MSELoss()
        if loss_name not in {"mse", "l1"}:
            raise ValueError("loss должен быть mse или l1")

        snr_values = config.get("train_snr_db", [-5.0, 15.0])
        if len(snr_values) != 2 or float(snr_values[0]) > float(snr_values[1]):
            raise ValueError("train_snr_db должен содержать [min, max]")
        snr_range = (float(snr_values[0]), float(snr_values[1]))
        noise_generator = NoiseGenerator(config.get("noise", {}))
        validation_pairs = self._validation_pairs(
            val_files, noise_generator, snr_range, int(config.get("validation_seed", 2026))
        )
        max_val_files = int(config.get("max_val_files", 0))
        if max_val_files > 0:
            validation_pairs = validation_pairs[:max_val_files]

        epochs = int(config.get("epochs", 10))
        batch_size = int(config.get("batch_size", 256))
        segment_frames = int(config.get("segment_frames", 64))
        patience = int(config.get("early_stopping_patience", 0))
        if epochs <= 0 or batch_size <= 0 or segment_frames <= 0:
            raise ValueError("epochs, batch_size и segment_frames должны быть положительными")
        best_loss = float("inf")
        best_state: dict[str, torch.Tensor] | None = None
        stale_epochs = 0
        self.history = {"train_loss": [], "val_loss": []}
        self.training_metadata = {
            "seed": seed,
            "device": str(device),
            "torch_threads": torch.get_num_threads(),
            "train_files": len(train_files),
            "validation_pairs": len(validation_pairs),
            "parameter_count": self.parameter_count,
            "best_epoch": None,
            "epoch_seconds": [],
        }
        started = time.perf_counter()

        for epoch in range(epochs):
            epoch_started = time.perf_counter()
            self.network.train()
            train_losses: list[float] = []
            max_train_files = int(config.get("max_train_files", 0))
            for file_number, (index, waveform) in enumerate(loader):
                if max_train_files > 0 and file_number >= max_train_files:
                    break
                clean = waveform.numpy()

                noise_seed, snr_seed = np.random.SeedSequence([seed, epoch, int(index)]).spawn(2)
                noise = noise_generator.generate(
                    len(clean), SAMPLE_RATE, np.random.default_rng(noise_seed)
                )
                snr = float(np.random.default_rng(snr_seed).uniform(*snr_range))
                noisy, target, _ = mix_at_snr(clean, noise, snr)
                train_losses.extend(
                    self._train_pair(
                        noisy,
                        target,
                        optimizer,
                        criterion,
                        device,
                        batch_size,
                        segment_frames,
                        torch_generator,
                    )
                )
                if (file_number + 1) % 1000 == 0:
                    print(
                        f"epoch {epoch + 1:02d}: {file_number + 1}/{len(train_files)} train WAV",
                        flush=True,
                    )

            self.network.eval()
            with torch.no_grad():
                val_losses = [
                    float(self._loss_for_pair(noisy, clean, criterion, device).cpu())
                    for noisy, clean in validation_pairs
                ]
            train_loss = float(np.mean(train_losses))
            val_loss = float(np.mean(val_losses))
            self.history["train_loss"].append(train_loss)
            self.history["val_loss"].append(val_loss)
            self.training_metadata["epoch_seconds"].append(time.perf_counter() - epoch_started)
            print(
                f"epoch {epoch + 1:02d}/{epochs}: "
                f"train_loss={train_loss:.6f}, val_loss={val_loss:.6f}"
                f", seconds={self.training_metadata['epoch_seconds'][-1]:.1f}",
                flush=True,
            )
            if val_loss < best_loss:
                best_loss = val_loss
                best_state = {
                    key: value.detach().cpu().clone()
                    for key, value in self.network.state_dict().items()
                }
                stale_epochs = 0
                self.training_metadata["best_epoch"] = epoch + 1
            else:
                stale_epochs += 1
            self.training_metadata["total_seconds"] = time.perf_counter() - started
            if config.get("training_output"):
                output = Path(config["training_output"])
                output.mkdir(parents=True, exist_ok=True)
                self.save(output / "last.pt")
                if stale_epochs == 0:
                    self.save(output / "best.pt")
                (output / "history.json").write_text(
                    json.dumps({"history": self.history, **self.training_metadata}, indent=2),
                    encoding="utf-8",
                )
            if patience > 0 and stale_epochs >= patience:
                break

        if best_state is None:
            raise RuntimeError("Обучение не выполнило ни одной эпохи")
        self.network.load_state_dict(best_state)
        self.network.to("cpu").eval()

    def denoise(self, waveform: np.ndarray, sample_rate: int = SAMPLE_RATE) -> np.ndarray:
        if self.network is None:
            raise RuntimeError("Сначала обучите или загрузите модель")
        if sample_rate != SAMPLE_RATE:
            raise ValueError(f"Модель ожидает sample_rate={SAMPLE_RATE}")
        audio = np.asarray(waveform)
        if audio.ndim != 1 or not len(audio) or not np.isfinite(audio).all():
            raise ValueError("Ожидается непустой конечный mono-массив")
        original = torch.from_numpy(audio.astype(np.float32, copy=True))
        spectrum = stft(original, self.stft_config)
        features = torch.log1p(spectrum.abs())
        self.network.eval()
        with torch.no_grad():
            if self.architecture == "ffn":
                inputs = frame_context(features, self.context, self.context)
                mask = self.network(inputs)
            else:
                mask = self.network(features[None, None])[0, 0]
            enhanced = istft(spectrum * mask, len(original), self.stft_config)
        return np.clip(enhanced.cpu().numpy(), -1.0, 1.0).astype(np.float32)

    def save(self, path: Path) -> None:
        if self.network is None:
            raise RuntimeError("Нечего сохранять: сеть не инициализирована")
        payload = {
            "format_version": 1,
            "architecture": self.architecture,
            "stft": self.stft_config.to_dict(),
            "context": self.context,
            "hidden_sizes": self.hidden_sizes,
            "cnn_channels": self.cnn_channels,
            "cnn_kernel_size": self.cnn_kernel_size,
            "dropout": self.dropout,
            "config": self.config,
            "history": self.history,
            "training_metadata": self.training_metadata,
            "state_dict": {
                key: value.detach().cpu() for key, value in self.network.state_dict().items()
            },
        }
        path = Path(path)
        path.parent.mkdir(parents=True, exist_ok=True)
        torch.save(payload, path)

    @classmethod
    def load(cls, path: Path) -> "Model":
        payload = torch.load(Path(path), map_location="cpu", weights_only=True)
        required = {"architecture", "stft", "state_dict"}
        if not isinstance(payload, dict) or not required <= payload.keys():
            raise ValueError("Неподдерживаемый или повреждённый checkpoint")
        model = cls()
        config = dict(payload.get("config", {}))
        config.update(
            {
                "architecture": payload["architecture"],
                "n_fft": payload["stft"]["n_fft"],
                "hop_length": payload["stft"]["hop_length"],
                "context": payload.get("context", 2),
                "hidden_sizes": payload.get("hidden_sizes", [256, 128]),
                "cnn_channels": payload.get("cnn_channels", [8, 16, 8]),
                "cnn_kernel_size": payload.get("cnn_kernel_size", 3),
                "dropout": payload.get("dropout", 0.0),
            }
        )
        torch.set_num_threads(int(config.get("torch_threads", 2)))
        model._configure(config)
        if model.network is None:
            raise RuntimeError("Не удалось создать сеть")
        model.network.load_state_dict(payload["state_dict"])
        model.network.eval()
        model.history = payload.get("history", {"train_loss": [], "val_loss": []})
        model.training_metadata = payload.get("training_metadata", {})
        return model
