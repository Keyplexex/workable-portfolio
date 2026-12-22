import json
import shutil
import subprocess
import sys
import zipfile
from pathlib import Path

import torch

from denoise_lab import (
    evaluate,
    predict_manifest,
    read_manifest,
    resolve_audio,
    safe_extract,
    validate_predictions,
)
from model import Model
from scripts.setup_data import download_file, get_download_url
from scripts.validation_suite import sha256


def main():
    selection = json.loads(Path("evaluation/selection.json").read_text())
    checkpoint = Path("artifacts/final.pt")
    if sha256(checkpoint) != selection["checkpoint_sha256"]:
        raise ValueError("Финальный checkpoint не совпадает с выбранным")
    torch.set_num_threads(2)
    validation = Path("data/val.jsonl")
    clean = resolve_audio(validation, read_manifest(validation)[0], "clean")
    subprocess.run(
        [
            sys.executable,
            "-m",
            "scripts.check_solution",
            "--checkpoint",
            str(checkpoint),
            "--config",
            "configs/final.json",
            "--clean-wav",
            str(clean),
        ],
        check=True,
    )
    model = Model.load(checkpoint)
    predict_manifest(model, Path("data/test.jsonl"), Path("results/test"))
    rows = validate_predictions(Path("data/test.jsonl"), Path("results/test"))
    print("Validated", len(rows), "test WAV", flush=True)
    paired = Path("data/test_paired.jsonl")
    if not paired.exists():
        archive = Path("artifacts/hw08-test-clean.zip")
        download_file(get_download_url("https://disk.yandex.ru/d/jMk4mQTC_e-vRA"), archive)

        with zipfile.ZipFile(archive) as handle:
            for info in handle.infolist():
                if info.is_dir():
                    continue
                target = Path(info.filename)
                if target.exists():
                    raise FileExistsError(f"Архив перезаписал бы {target}")
        safe_extract(archive, Path("."))
    summary = evaluate(paired, Path("results/test"), Path("results/test_metrics"))
    shutil.copy2("results/test_metrics/summary.json", "evaluation/test.json")
    shutil.copy2("results/test_metrics/per_file.csv", "evaluation/test_per_file.csv")
    print("FINAL TEST", json.dumps(summary["overall"], ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
