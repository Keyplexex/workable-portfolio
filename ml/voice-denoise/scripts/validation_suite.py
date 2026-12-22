import argparse
import csv
import hashlib
import json
import platform
import subprocess
import sys
from pathlib import Path

import numpy as np
import torch

from denoise_lab import IdentityModel, evaluate, make_listening_report, predict_manifest
from model import Model

CONFIGS = {
    "ffn": "configs/experiment.json",
    "cnn": "configs/cnn.json",
    "ffn_dropout": "configs/ffn_dropout.json",
    "ffn_weight_decay": "configs/ffn_weight_decay.json",
    "ffn_sgd": "configs/ffn_sgd.json",
    "ffn_simple_noise": "configs/ffn_simple_noise.json",
}
MANIFEST = Path("artifacts/val_fixed/manifest.jsonl")


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def fixed_provenance():
    config = json.loads(Path(CONFIGS["ffn"]).read_text())
    signature = hashlib.sha256()
    files = sorted(MANIFEST.parent.glob("*/*.wav"))
    for path in files:
        signature.update(str(path.relative_to(MANIFEST.parent)).encode())
        signature.update(bytes.fromhex(sha256(path)))
    metadata = {
        "command": "python -m scripts.make_pairs --manifest data/val.jsonl --output artifacts/val_fixed --config configs/experiment.json --seed 2026 --snr -5 0 5 10 15",
        "seed": 2026,
        "snrs": [-5, 0, 5, 10, 15],
        "noise": config["noise"],
        "manifest_sha256": sha256(MANIFEST),
        "wav_files": len(files),
        "wav_sha256": signature.hexdigest(),
        "source_manifest_sha256": sha256("data/val.jsonl"),
    }
    path = MANIFEST.parent / "provenance.json"
    if path.exists() and json.loads(path.read_text()) != metadata:
        raise ValueError("Фиксированная validation изменилась")
    path.write_text(json.dumps(metadata, ensure_ascii=False, indent=2), encoding="utf-8")
    return metadata


def run(name, train=False):
    torch.set_num_threads(2)
    print(f"START {name}", flush=True)
    provenance = fixed_provenance()
    checkpoint = Path(f"artifacts/{name}.pt")
    if train and name != "identity":
        if checkpoint.exists():
            raise FileExistsError(f"{checkpoint}: эксперимент уже обучен")
        subprocess.run(
            [
                sys.executable,
                "-u",
                "run_experiment.py",
                "--config",
                CONFIGS[name],
                "--checkpoint",
                str(checkpoint),
                "--train-only",
            ],
            check=True,
        )
    model = IdentityModel() if name == "identity" else Model.load(checkpoint)
    predictions = Path(f"results/val_{name}")
    timing = predict_manifest(model, MANIFEST, predictions)
    print(f"PREDICTED {name}, RTF={timing['real_time_factor']:.6f}", flush=True)
    metrics_dir = Path(f"results/val_{name}_metrics")
    summary = evaluate(MANIFEST, predictions, metrics_dir)
    make_listening_report(MANIFEST, predictions, Path(f"results/val_{name}.html"), limit=6)
    report = {
        "name": name,
        "config_path": CONFIGS.get(name),
        "config": {} if name == "identity" else model.config,
        "parameter_count": 0 if name == "identity" else model.parameter_count,
        "history": {} if name == "identity" else model.history,
        "training_metadata": {} if name == "identity" else model.training_metadata,
        "checkpoint_sha256": None if name == "identity" else sha256(checkpoint),
        "validation_provenance": provenance,
        "versions": {
            "python": platform.python_version(),
            "torch": str(torch.__version__),
            "numpy": np.__version__,
        },
        "timing": {k: v for k, v in timing.items() if k != "per_file"},
        "metrics": summary,
    }
    output = Path("evaluation")
    output.mkdir(exist_ok=True)
    (output / f"{name}.json").write_text(
        json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8"
    )

    (output / f"{name}_per_file.csv").write_bytes((metrics_dir / "per_file.csv").read_bytes())
    means = summary["overall"]["mean"]
    print(
        f"DONE {name}: SI-SDRi={means['si_sdr_improvement_db']:.3f}, SNRi={means['snr_improvement_db']:.3f}, STOI={means['stoi_output']:.4f}",
        flush=True,
    )


def comparison():
    records = []
    for name in ["identity", *CONFIGS]:
        path = Path(f"evaluation/{name}.json")
        if not path.exists():
            continue
        item = json.loads(path.read_text())
        records.append(
            {
                "configuration": name,
                "parameters": item["parameter_count"],
                "rtf": item["timing"]["real_time_factor"],
                **item["metrics"]["overall"]["mean"],
            }
        )
    if records:
        with Path("evaluation/comparison.csv").open("w", newline="") as handle:
            writer = csv.DictWriter(handle, fieldnames=list(records[0]))
            writer.writeheader()
            writer.writerows(records)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--names", nargs="+", choices=["identity", *CONFIGS], required=True)
    parser.add_argument("--train", action="store_true")
    args = parser.parse_args()
    for name in args.names:
        run(name, train=args.train)
    comparison()


if __name__ == "__main__":
    main()
