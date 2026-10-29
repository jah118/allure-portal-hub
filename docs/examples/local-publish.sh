#!/bin/sh
# Publish a local test run from any repository checkout. One-time setup in the hub checkout:
#   npm ci --ignore-scripts
# Repository, branch and commit come from this checkout's git remote "origin" and HEAD.
set -eu
HUB=${HUB:-$HOME/allure-portal-hub}
: "${ALLURE_TOKEN:?set ALLURE_TOKEN to a project token from the portal}"

# Run the tests with your normal Allure reporter, for example:
#   mvn test                    -> target/allure-results
#   ./gradlew test              -> build/allure-results
#   dotnet test                 -> bin/<Configuration>/<framework>/allure-results
#   pytest --alluredir=allure-results
#   npx playwright test         -> allure-results
# Test failures still publish; the Allure exit status is returned at the end.
node "$HUB/ci/local.mjs" "${1:-allure-results}"
