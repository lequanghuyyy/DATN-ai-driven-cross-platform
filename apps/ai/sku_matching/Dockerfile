FROM python:3.12-slim@sha256:5b5fe805d367f8f5a359ded6ab2652b7f9a206453ee6ee789c0045ba6ec15016
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 OMP_NUM_THREADS=2 OPENBLAS_NUM_THREADS=2
RUN apt-get update && apt-get install -y --no-install-recommends libgomp1 && apt-get clean
WORKDIR /app
COPY requirements-*.txt /app/sku_matching/
RUN pip install --no-cache-dir -r sku_matching/requirements-serve.txt
COPY . /app/sku_matching
RUN useradd --uid 10001 --no-create-home matcher
USER 10001
# No EXPOSE or published port. Compose connects only the private backend network.
CMD ["uvicorn", "sku_matching.serve:app", "--host", "0.0.0.0", "--port", "8092", "--workers", "1", "--no-access-log", "--limit-concurrency", "32", "--timeout-keep-alive", "5", "--h11-max-incomplete-event-size", "16384"]
