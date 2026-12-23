# AI03-06 · Image experiment 1.0.0

Offline research CLI; no service, shop API or operational DB writes. M3a is the same Logistic Regression as M2a; M3b is the same LightGBM as M2b. They append ten numeric image features to the exact 38 M2 features. Training samples, weights, 120 tree rounds, validation family roles, calibration method and frozen review thresholds stay fixed. No hyperparameter or threshold search is performed for M3.

## Encoder and evidence

- [CLIP ONNX model card](https://huggingface.co/Xenova/clip-vit-base-patch32), MIT, exported from [OpenAI CLIP](https://huggingface.co/openai/clip-vit-base-patch32); [upstream license](https://github.com/openai/CLIP/blob/main/LICENSE).
- Revision `6b7c523703ae26e39be4b03774966f8571c7f523`; quantized vision ONNX 89,117,001 bytes; SHA-256 `583fd1110a514667812fee7d684952aaf82a99b959760c8d7dca7e0ab9839299`.
- `image-model-pin.json` records every public file hash, processor and revision. Inference is CPU, two intra-op threads, one inter-op thread. RGB → bicubic short edge 224 → centered 224 crop → pinned CLIP normalization → 512-dimensional unit vector. Resize uses floor for the longer dimension and crop offset.
- Cache key hashes actual decoded RGB content, encoder pin, preprocessing revision and numerical runtime. Cache payload is numeric `.npy`, with checksum/shape/finite/unit-norm checks and no pickle. Cache inside this repo must be gitignored.
- The reader confines resolved paths to an explicitly authorized root; checks actual bytes and decoded pixels against the dataset manifest. Cross-split copies, including recompressed equal pixels, fail evaluation before encoding. Unreadable/missing referenced images are recorded as errors and take the evaluated M2 fallback. Missing references and read errors have separate flags. Changed readable content fails closed and requires a new dataset manifest.
- Image level `parent`, `variant`, or unknown is preserved as flags. Up to four declared images per listing are deduplicated by decoded content, averaged, then normalized. Ten appended features are cosine, available, missing-any/both, error-any, parent-any/both, byte/pixel duplicate and unknown-level-any. Paths, asset IDs, labels and sales are never numeric features. Two missing images are never duplicates.
- When either listing has no usable vector, `ImageModel.predict` returns **exactly the corresponding frozen calibrated M2 probability**, independent of M3 calibration. Image similarity never overrides AI03-03 hard conflicts. Encoder checksum/context failures stop the experiment; they do not grant permission to use a different encoder.

## Reproduction

Use Python 3.12 and the pinned dependencies in `requirements-data.txt`, `requirements-retrieval.txt`, `requirements-pairs.txt`, `requirements-images.txt`. Run from `apps/ai`. Every output directory must be new/empty; restricted output and embedding caches belong under ignored `data/sku_matching` or `results`.

Optional public-weight download, explicitly invoked by the operator, sends no local data:

```powershell
python -m sku_matching.image_download --out data/sku_matching/models/clip-6b7c523703ae
```

For the accepted local H&M experiment (adjust only authorized input paths, use a new output directory for reruns):

```powershell
$imageTaskArgs = @(
  '--dataset','data/sku_matching/ai03-02-v0.1.2-a',
  '--m2-artifact','data/sku_matching/pair-v1-calibrated-b',
  '--trusted-m2-sha','19f57df088f5045f2449103be0e21e89c798e5999ecb71c0f14e1a85643c3f7d',
  '--images-root','../../octoflow_hm_products/octoflow_hm_products/anh_san_pham',
  '--image-model-dir','data/sku_matching/models/clip-6b7c523703ae',
  '--image-cache','data/sku_matching/image-v1-cache'
)
python -m sku_matching.image_cli train @imageTaskArgs --m2-training data/sku_matching/pair-v1-trained-a --trusted-training-sha ec2cb313a70ad6895ebe27b3121dc45d3e1224a9b03ae22a590a6239ba84c2a6 --out data/sku_matching/image-v1-trained-a
$imageEvalArgs = @(
  '--artifact','data/sku_matching/image-v1-trained-a',
  '--trusted-registry-sha','d9f0a03ec9ea89b59ca84f856395b45b4c07708b4713ac217c53e3a0f0d2eb6c',
  '--index','data/sku_matching/retrieval-v1-final-index-a',
  '--model-dir','data/sku_matching/models/minilm-e8f8c211226b',
  '--text-cache','data/sku_matching/image-v1-text-cache'
)
python -m sku_matching.image_cli evaluate @imageTaskArgs @imageEvalArgs --out results/ai03-06/validation-a
python -m sku_matching.image_cli seal @imageTaskArgs @imageEvalArgs --out results/ai03-06/sealed-protocol
python -m sku_matching.image_cli evaluate @imageTaskArgs @imageEvalArgs --split test --allow-heldout-test --protocol results/ai03-06/sealed-protocol/protocol.json --trusted-protocol-sha 52b1204a14e0483592a6fb4f9d614611b657fc0f93c9309a73ae6fc6aac4fa2a --out results/ai03-06/test-a
```

The external registry and protocol digests are operator trust anchors. A changed code hash, schema, dataset, index, encoder, frozen M2 lineage or model artifact rejects held-out evaluation. Do not recompute a trusted digest to accept an unexpected artifact. `infer` uses the same evaluation arguments and emits eight sampled probabilities for a smoke check; it is an offline demonstration, not a serving endpoint.

## Protocol and interpretation

`seal` locks code hashes, model artifacts and criteria before test feature encoding/scoring. Primary outcome: M3b minus M2b sampled-pair F1 at 0.5. Images are adopted only when observed gain ≥0.005, paired component-bootstrap 95% lower bound >0, and no protocol's resolved review precision drops more than 0.01. Otherwise prefer M2b. This numerical choice never enables high: labels are synthetic, known-no-match is tiny, and operational evidence is insufficient.

Baselines B0/B1/B2/M1/HYBRID and M2/M3 use the same answer-independent AI03-04 union, with exact retrieval cosine evidence. Tables report common-pool ranking; B0/B1 keep zero-score abstentions. The `no_guard_research_only` branch uses the same raw union and authorization scope, omits only hard-conflict filtering, emits `write_eligible=false`, and has no runtime endpoint or switch. It is not an approval path.

Clusters use deterministic complete-link merges on fixed-pool edges: **every** cross-pair must have enough score, pass the independent 03 gate, and have distinct channels. Unsupported A–B–C chains cannot merge. Missing edges do not imply positive matches. Cluster purity and pairwise counts use known identities and report unknown exclusions and singleton coverage. Core-proxy cluster metrics are not applicable because that protocol retrieves only external→Core edges. Cluster metrics are descriptive point estimates; no cluster-metric CI is claimed.

Pair CIs use 1,000 seeded dyadic family/image-component resamples: same-component pair gets its component multiplicity; cross-component pair gets the product of both multiplicities. Query precision/coverage CIs resample complete components. These are exploratory bootstrap intervals on generated data, not proof of production calibration or the high-precision target. Precision denominator excludes unresolved target identities, which are reported separately; coverage includes them.

Latency is measured warm batch feature/model time amortized across queries plus measured per-query ranking/gate time. Encoder/index setup and cold image encoding have separate totals. RSS is sampled every 10 ms. External inference calls/cost are zero; local compute electricity/amortization are not metered. CPU measurements are local research timings, not service load-test guarantees.

## Notebook

`../notebooks/AI03-06-image-experiment.ipynb` checks device, source and rights; requires explicit Drive opt-in; uses CLI workflow for prepare/train/seal/test/inference; plots and saves artifacts. The default source consists of newly authored CC0 geometric front/oblique projections. No H&M or customer data is mounted, copied or uploaded. A local clean-kernel smoke with the pinned CLIP model is:

```powershell
$env:AI03_IMAGE_MODEL_DIR = (Resolve-Path 'data/sku_matching/models/clip-6b7c523703ae').Path
python -m sku_matching.image_notebook smoke --notebook notebooks/AI03-06-image-experiment.ipynb --out results/ai03-06/notebook-smoke-b
python -m pytest -q tests/test_sku_matching_images.py
```

The clean notebook retains empty outputs and execution counts. It trains its own small synthetic M2/M3; the accepted frozen H&M M2 is unchanged. Omitting the image model runs an explicitly marked missing-image control. Real Colab/GPU execution, real camera-angle invariance, WDC and independent two-person labels remain **NOT_RUN**. Different original H&M image references are reported as different images, never described as verified camera angles. Title-language slices use a diacritic heuristic and are labeled as a proxy.
