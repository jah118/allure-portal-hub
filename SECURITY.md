# Security policy

## Supported versions

Only the [latest release](https://github.com/jah118/allure-portal-hub/releases/latest) gets security fixes.

## Report a vulnerability

Please do not open a public issue.
Report it privately through [GitHub security advisories](https://github.com/jah118/allure-portal-hub/security/advisories/new).

Include the affected version, how to reproduce it, and the impact you expect.
You should get a reply within a week. Once a fix is released, the advisory is published with credit unless you prefer otherwise.

## Scope

In scope: the portal (`ghcr.io/jah118/allure-portal-hub`), the CI publisher image (`ghcr.io/jah118/allure-portal-hub-ci`),
the GitHub Action in `action.yml`, and the example configurations in `docs/`.

Vulnerabilities in [Allure Report Storage](https://github.com/allure-framework/allure-report-storage)
or the Allure CLI belong upstream, unless this project uses them in an unsafe way.
