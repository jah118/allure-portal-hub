#!/bin/sh
# Publish a local test run from any repository checkout. One-time setup in the hub checkout:
#   npm ci --ignore-scripts
# Repository, branch and commit come from this checkout's git remote "origin" and HEAD.
set -eu
HUB=${HUB:-$HOME/allure-portal-hub}
: "${ALLURE_TOKEN:?set ALLURE_TOKEN to a project token from the portal}"

# Run the tests with your normal Allure reporter, for example:
#   mvn clean test              -> target/allure-results
#   ./gradlew test              -> build/allure-results
#   dotnet test                 -> bin/<Configuration>/<framework>/allure-results
#   pytest --alluredir=allure-results
#   npx playwright test         -> allure-results
# Run this after tests, even if they failed; this script returns the Allure exit status.
[ -n "${1:-}" ] || set -- allure-results
node "$HUB/ci/local.mjs" "$@"
