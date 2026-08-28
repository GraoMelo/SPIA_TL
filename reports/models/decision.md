# T03 model decision

Measured on 2026-08-28, WSL2 Ubuntu 26.04, AMD Ryzen 5 PRO 3500U (AVX2 only).

| model_id | sha256 | dim | bytes | chunks/s (batch 128) | accepted |
|---|---|---|---|---|---|
| sepia-embed-mini INT8 avx512_vnni | 0d12e8bf7590facb95219e5470c20fb85617ab09831630dbbbd4d32e671b4fe0 | 384 | 78 MB | 111.7 | **no** |
| sepia-ner fp32 | 60c7ef3dd210f2e86a19f35027ffff629a74914875aa995e28452293cd69f1ef | — | 486 MB | not probed | no |

Reject `sepia-embed-mini` for production on this class of CPU: p95 batch-64 is 1007 ms and peak throughput is 111.7 chunks/s against the 800 chunks/s hot-queue gate. Root cause: INT8 export used `--avx512_vnni` on a CPU without AVX-512. AVX2 re-quant was started then aborted.

CI continues to use `deterministic` (384d, L2=1). Production choice deferred until AVX2 (or unquantized) MiniLM is re-measured, or until hardware with VNNI is the bench host.

No Matryoshka curve: MiniLM is 384d without Matryoshka training. NER fine-tune skipped (forensic entities of high value are regex).
