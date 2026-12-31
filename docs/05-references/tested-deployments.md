# Tested deployments

Eight AWS configurations passed with **vLLM 0.36.0** between December 27 and 30, 2026. The tests
used several development builds of LVX Deploy. See
[Supported inference](../03-guides/supported-inference.md) for the current support contract.

## vLLM 0.36.0 on AWS

Each configuration built an image, started a service, and served authenticated chat and streaming
requests. Each used an 8,192-token context and one NVIDIA GPU per instance, with the same instance
type for the build and service. The model links point to the exact revisions tested.

| Model                                                                                                                                  | Build and service | GPU  | AWS region  |
| -------------------------------------------------------------------------------------------------------------------------------------- | ----------------- | ---- | ----------- |
| [Qwen2.5 0.5B Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct/tree/7ae557604adf67be50417f59c2c2f167def9a775)               | `g4dn.xlarge`     | T4   | `us-east-1` |
| [Qwen3.5 4B](https://huggingface.co/Qwen/Qwen3.5-4B/tree/851bf6e806efd8d0a36b00ddf55e13ccb7b8cd0a)                                     | `g6.xlarge`       | L4   | `us-east-1` |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a)                                     | `g5.xlarge`       | A10G | `us-east-2` |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a)                                     | `g6.2xlarge`      | L4   | `us-east-2` |
| [Qwen3.8 27B FP8](https://huggingface.co/Qwen/Qwen3.8-27B-FP8/tree/c3a462cc3d38cf351f3b26cbd763469eeb74ef81)                           | `g6e.4xlarge`     | L40S | `us-east-1` |
| [Ministral 3 8B Instruct](https://huggingface.co/mistralai/Ministral-3-8B-Instruct-2512/tree/d2ff65a33fc5f72d77a65a2bc366feefd44ca320) | `g6.2xlarge`      | L4   | `us-east-1` |
| [Llama 3.1 8B Instruct](https://huggingface.co/meta-llama/Llama-3.1-8B-Instruct/tree/0e9e39f249a16976918f6564b8830bc894c89659)         | `g5.2xlarge`      | A10G | `us-east-1` |
| [Gemma 4 E4B-it](https://huggingface.co/google/gemma-4-E4B-it/tree/4ecc2ba63bcac23ba4a767fc87025b1450f84c9c)                           | `g6e.2xlarge`     | L40S | `us-east-1` |

The T4 test covered key rotation, rate limits, scaling to zero, and recovery. Each of the other
seven configurations completed 150 measured streaming requests without failures and exercised
two-instance overlap. The gated Llama test used configured Hugging Face credentials.

Both Qwen3.5 9B runs used `max-num-seqs=128`. A separate fresh-image test verified that the CLI
[applies the limit automatically on the L4](../03-guides/supported-inference.md#runtime). For the
A10G, pass `--runtime-arg max-num-seqs=128` to reproduce the tested settings.

## Quick start

On December 27, 2026, the [quick start](../01-getting-started/03-quick-start.md) passed on commit
[`570421f`](https://github.com/lvx-deploy/lvx/commit/570421f761f21c3e6a71a1b48dc1e08560760b10),
released as [v0.1.0](https://github.com/lvx-deploy/lvx/releases/tag/v0.1.0). It used
`Qwen/Qwen2.5-0.5B-Instruct` with that release’s default `vllm@v0.34.0` settings and `g5.xlarge` for
both the image worker and the service in `us-east-1`.

The API rejected missing and invalid keys. With a valid key, the test listed models and received
both streaming and non-streaming chat responses. A repeat deployment made no changes, and project
teardown passed. This check did not repeat the November performance tests.

## Tested configurations

The earlier November 2026 tests used vLLM 0.34.0. Each of the seven configurations below served an
authenticated API and completed 150 measured streaming requests without failures. They used
different development builds and were not all retested on v0.1.0.

- **Runtime** — `vllm@v0.34.0`
- **AWS region** — `us-east-1`
- **Hardware** — `x86_64` with one NVIDIA GPU per instance and the same instance type for build and
  service
- **Context** — 8,192 tokens for prompt and output combined

Each run pinned a model revision. The linked Hugging Face model cards describe the checkpoints and
access requirements and may have changed since testing.

| Model / checkpoint                                                                       | Weight precision | Build and service instance | GPU  | Test date  |
| ---------------------------------------------------------------------------------------- | ---------------- | -------------------------- | ---- | ---------- |
| [Qwen3.5 4B](https://huggingface.co/Qwen/Qwen3.5-4B)                                     | BF16             | `g6.xlarge`                | L4   | 2026-11-25 |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B)                                     | BF16             | `g5.xlarge`                | A10G | 2026-11-29 |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B)                                     | BF16             | `g6.2xlarge`               | L4   | 2026-11-26 |
| [Ministral 3 8B Instruct](https://huggingface.co/mistralai/Ministral-3-8B-Instruct-2512) | Native FP8       | `g6.2xlarge`               | L4   | 2026-11-28 |
| [Llama 3.1 8B Instruct](https://huggingface.co/meta-llama/Llama-3.1-8B-Instruct)         | BF16             | `g5.2xlarge`               | A10G | 2026-11-28 |
| [Gemma 4 E4B-it](https://huggingface.co/google/gemma-4-E4B-it)                           | BF16             | `g6e.2xlarge`              | L40S | 2026-11-28 |
| [Qwen3.8 27B FP8](https://huggingface.co/Qwen/Qwen3.8-27B-FP8)                           | Native FP8       | `g6e.4xlarge`              | L40S | 2026-11-29 |

## What the tests demonstrated

Each configuration completed image build, service startup, authenticated model listing, chat
completions, and streaming through the load balancer and `lvx-auth`.

| Area                | What the runs exercised                                                                            |
| ------------------- | -------------------------------------------------------------------------------------------------- |
| Deployment          | Detach and resume, replacement instances, scaling to zero and restoring capacity, project teardown |
| Access and logging  | Key rate limits, token rotation, usage events, and privacy checks                                  |
| Model compatibility | Loading and chat templates across Qwen, Ministral, Llama, and Gemma                                |
| Gated access        | Download of the official Llama checkpoint with configured Hugging Face credentials                 |
| Text-only input     | Applicable Qwen, Ministral, and Gemma runs accepted text chat and rejected media inputs.           |

### Reading the hardware results

- **Qwen3.5 9B** ran on an A10G and an L4 with the same pinned checkpoint. The hosts also differed
  in CPU and RAM.
- **Checkpoint sizes** ranged from a 4B Qwen model to a 27B native-FP8 model on one GPU.
- **Gemma E4B** describes effective parameters. The label alone doesn't tell you how much memory the
  weights require.

## Scope of the results

- Each result applies to its recorded model revision, runtime digest, instance type, context length,
  date, and CLI candidate.
- The results span multiple CLI revisions. No single release candidate ran every configuration.
- Other compatible models can be used. These tests don't establish model quality, production
  capacity, or fit at another context length.
- Allow time for startup. Some runs spent tens of minutes reading checkpoint data from storage
  alone.

Compare [instance types](../03-guides/instance-types.md) for your workload or follow the
[quick start](../01-getting-started/03-quick-start.md) to deploy a first API.
