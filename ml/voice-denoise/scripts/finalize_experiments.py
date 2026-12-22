import importlib.metadata
import json
import shutil
from pathlib import Path

import torch

from denoise_lab import IdentityModel, predict_manifest
from model import Model
from scripts.validation_suite import CONFIGS, MANIFEST, comparison, fixed_provenance, sha256


def main():
    names = ["identity", *CONFIGS]
    reports = {}
    for name in names:
        path = Path(f"evaluation/{name}.json")
        if not path.exists():
            raise ValueError(f"Ещё не завершён эксперимент {name}")
        reports[name] = json.loads(path.read_text())
    fixed_provenance()
    torch.set_num_threads(2)

    for name in names:
        model = IdentityModel() if name == "identity" else Model.load(Path(f"artifacts/{name}.pt"))
        timing = predict_manifest(model, MANIFEST, Path(f"results/val_{name}"), overwrite=True)
        reports[name]["timing"] = {k: v for k, v in timing.items() if k != "per_file"}
        reports[name]["timing"]["measurement_conditions"] = (
            "sequential CPU inference; 2 PyTorch threads; no concurrent experiment training"
        )
        reports[name]["source_sha256"] = {
            name: sha256(name) for name in ["model.py", "noise.py", "run_experiment.py"]
        }
        Path(f"evaluation/{name}.json").write_text(
            json.dumps(reports[name], ensure_ascii=False, indent=2), encoding="utf-8"
        )
        print(name, "RTF", timing["real_time_factor"], flush=True)
    eligible = [
        name
        for name in CONFIGS
        if reports[name]["metrics"]["overall"]["mean"]["snr_improvement_db"] > 0
        and reports[name]["metrics"]["overall"]["mean"]["stoi_improvement"] >= 0
    ]
    if not eligible:
        raise ValueError("Нет модели с положительными SNRi и STOIi; требуется анализ")
    selected = max(
        eligible,
        key=lambda name: reports[name]["metrics"]["overall"]["mean"]["si_sdr_improvement_db"],
    )
    shutil.copy2(f"artifacts/{selected}.pt", "artifacts/final.pt")
    shutil.copy2(CONFIGS[selected], "configs/final.json")
    selection = {
        "selected": selected,
        "eligible": eligible,
        "rule": "Максимум среднего validation SI-SDRi среди моделей с SNRi > 0 и STOIi >= 0. Test и личные записи не использованы для выбора.",
        "checkpoint_sha256": sha256("artifacts/final.pt"),
        "metrics": reports[selected]["metrics"]["overall"]["mean"],
    }
    Path("evaluation/selection.json").write_text(
        json.dumps(selection, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    packages = [
        "numpy",
        "scipy",
        "soundfile",
        "torch",
        "pystoi",
        "matplotlib",
        "pytest",
        "jupyter",
        "nbformat",
        "nbclient",
        "nbconvert",
        "ipykernel",
    ]
    Path("requirements-lock.txt").write_text(
        "# Direct dependencies used by the verified Python 3.12 run\n"
        + "\n".join(f"{package}=={importlib.metadata.version(package)}" for package in packages)
        + "\n",
        encoding="utf-8",
    )
    comparison()
    print("SELECTED", selected, json.dumps(selection["metrics"]), flush=True)


if __name__ == "__main__":
    main()
