# Contributing

Thanks for helping. Bug reports, fixes, and docs improvements are welcome.

- **Bugs and ideas:** open an [issue](https://github.com/jah118/allure-portal-hub/issues/new/choose) first for anything larger than a small fix, so we can agree on the approach.
- **Security issues:** follow [SECURITY.md](SECURITY.md), not public issues.

## Set up

See [docs/development.md](docs/development.md) for tools, running locally, and the test suites.

## Before you open a pull request

1. Branch from `main` and keep the change focused on one thing.
2. Add or update tests for changed behavior, and docs for changed configuration or workflows.
3. Run the quick checks:

   ```sh
   make fast
   ```

   Without Make, run the commands in [Quick checks](docs/development.md#quick-checks).
   If you edit `internal/api/openapi.yaml`, regenerate the server code with `make openapi`.

4. Write commit messages in [Conventional Commits](https://www.conventionalcommits.org/) style, such as `fix(publish): ...` or `docs: ...`.

CI must pass before a pull request can merge.

By contributing, you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
