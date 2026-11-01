# Multi-project and concurrency checks

Run `npm run test:concurrency` after `npm ci --ignore-scripts`, with Go and the Linux Docker engine available.
The test builds the current Go portal, starts the immutable Storage image from `compose.yaml` in a disposable
container, and uses random loopback ports and a separate database. It never uses the deployment's `.env` or volumes.
The container and child processes stop afterward; generated reports, logs and `results.json` remain in
`.local/concurrency-*` for inspection. This is an opt-in local test, not part of the regular unit suite.

