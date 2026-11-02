# Allure Portal Hub

Host Allure 3 reports from multiple projects in one searchable portal.
Tests run locally or in CI; the official Allure CLI generates reports and publishes them through the hub to Allure Report Storage.

Reports and project metadata are **public**. Publishing requires a project token; administration requires sign-in.

## Start locally

You need Docker Compose with Linux containers and Git. The portal runs in Go; Node runs inside containers.
Install Node 22+ only if you want to publish directly from your computer.
On ARM64, Storage needs amd64 emulation: Docker Desktop includes it; Linux hosts need QEMU/binfmt.

1. Clone this repository and open its directory:

   ```sh
   git clone https://github.com/jah118/allure-portal-hub.git
   cd allure-portal-hub
   ```

2. Copy `.env.example` to `.env`. Set `ADMIN_PASSWORD` to at least 15 characters.
   Run this command and paste both output lines into `.env`, replacing the empty entries:

   ```sh
   docker run --rm node:24-bookworm-slim node -e "for (const name of ['STORAGE_BOOTSTRAP_TOKEN','STORAGE_SIGNING_SECRET']) console.log(name+'='+require('crypto').randomBytes(32).toString('hex'))"
   ```

   Keep these two secrets private and stable across restarts.

3. Start the services:

   ```sh
   docker compose up --build -d
   ```

4. Open [the portal](http://localhost:8080) and sign in as `admin` with your password.
   Create a project, then create a publishing token in its settings. Save the token; it is shown once.
   Reports are served separately at [localhost:8081](http://localhost:8081).

## Publish a report

Configure your test framework's Allure reporter to produce `allure-results`, then follow one guide:

| Where you run tests                          | Instructions                                            |
| -------------------------------------------- | ------------------------------------------------------- |
| Your computer                                | [Local publishing](docs/publishing.md#publish-locally)  |
| Gitea, Forgejo, GitHub, GitLab or Woodpecker | [CI publishing](docs/publishing.md#publish-from-ci)     |
| Share a single HTML file                     | [Portable reports](docs/publishing.md#portable-reports) |

The portal lets you search projects, filter branches, open the latest report, and browse history.
Reports opened through the portal include links back to their project and branch.
See [branch links](docs/publishing.md#branch-links) and [monorepos](docs/publishing.md#monorepos) for project setup.

## More help

- [Deployment, settings and backups](docs/deployment.md)
- [API guide](docs/api.md) — full reference at [localhost:8080/docs](http://localhost:8080/docs)
- [Development and tests](docs/development.md)
- [Releasing](docs/releasing.md)
- [Concurrency test results and limits](docs/concurrency-testing.md)

Inspired by [fescobar/allure-docker-service](https://github.com/fescobar/allure-docker-service) and its multi-project
report hosting.
Allure Portal Hub uses the official Allure 3 generator and Storage without modifying their report HTML or source.
