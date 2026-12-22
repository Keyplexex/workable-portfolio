# Шумоподавление речи

Модели FFN и CNN оценивают спектральную маску, по которой восстанавливается аудиосигнал. В проекте есть смешивание речи с шумом при заданном SNR, сценарии обучения и оценки и тесты звукового конвейера.

- [`model.py`](model.py) — обучение и применение спектральной маски.
- [`noise.py`](noise.py) и [`denoise_lab/`](denoise_lab/) — генерация шума, обработка сигнала и метрики SI-SDR и STOI.

Проверка на синтетическом сигнале:

```bash
python -m pip install -r requirements.txt
python -m scripts.smoke_test --output artifacts/smoke
```
