FROM python:3.12-slim@sha256:5b5fe805d367f8f5a359ded6ab2652b7f9a206453ee6ee789c0045ba6ec15016 AS runtime
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 OMP_NUM_THREADS=2 OPENBLAS_NUM_THREADS=2
RUN apt-get update && apt-get install -y --no-install-recommends libgomp1 && apt-get clean
WORKDIR /app
COPY requirements-serve.txt ./
RUN pip install --no-cache-dir --only-binary=:all: -r requirements-serve.txt
USER 10001:10001

FROM runtime AS forecast
COPY forecast/ ./forecast/
COPY artifacts/forecast/shop-hm/manifest.json ./artifacts/forecast/shop-hm/
COPY models/sku24h_hm.json models/sku24h_lgbm_hm.json models/sku24h_lgbm_hm.txt ./models/
ENV SHOP_MODEL_DIR=/app/artifacts/forecast/shop-hm
CMD ["uvicorn", "forecast.serve:app", "--host", "0.0.0.0", "--port", "8092", "--no-access-log"]

FROM runtime AS sync-health
COPY sync_health/ ./sync_health/
COPY artifacts/sync_health/iforest.json artifacts/sync_health/iforest.joblib ./artifacts/sync_health/
CMD ["uvicorn", "sync_health.serve:app", "--host", "0.0.0.0", "--port", "8091", "--no-access-log"]
