# CodeMentor AI Execution Engine

## Infrastructure

- Dedicated Ubuntu 24.04 Multipass VM
- VM: codementor-executor
- CPU: 2 vCPUs
- Memory: 3 GiB
- Disk: 25 GB
- Engine: Self-hosted Piston
- API: VM-local 127.0.0.1:2000

## Verified runtimes

- Python 3.12.0
- Go 1.16.2
- Node.js 20.11.1

## Installation

python3 execution-engine/install_runtimes.py

## Verification

python3 execution-engine/verify_runtimes.py

## Security

Runtime smoke tests are completed.
Sandbox security validation is pending.
Do not expose the Piston API publicly.
Runtime versions must be security-reviewed and
updated before production deployment.
