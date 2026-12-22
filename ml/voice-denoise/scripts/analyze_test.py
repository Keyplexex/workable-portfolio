import csv
import json
from pathlib import Path

import numpy as np

from denoise_lab import read_audio, read_manifest, resolve_audio


def main():
    manifest = Path("data/test_paired.jsonl")
    metrics = {
        row["id"]: row for row in csv.DictReader(Path("evaluation/test_per_file.csv").open())
    }
    groups = {"exact_clean_controls": [], "noisy": []}
    for row in read_manifest(manifest):
        clean = read_audio(resolve_audio(manifest, row, "clean"))
        noisy = read_audio(resolve_audio(manifest, row, "noisy"))
        key = "exact_clean_controls" if np.array_equal(clean, noisy) else "noisy"
        groups[key].append(metrics[row["id"]])
    result = {
        "note": "Post-hoc analysis only. Checkpoint selected on validation remains unchanged. Clean controls identified by exact sample equality between noisy and clean, not by tuning a threshold.",
    }
    for group, rows in groups.items():
        result[group] = {
            "files": len(rows),
            "mean": {
                key: float(np.mean([float(row[key]) for row in rows]))
                for key in rows[0]
                if key not in {"id", "group"}
            },
        }
    Path("evaluation/test_analysis.json").write_text(
        json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
