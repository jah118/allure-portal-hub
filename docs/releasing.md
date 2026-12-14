# Releasing

Push one new version tag from an up-to-date `main`. The workflow creates the GitHub release;
do not create a release manually first.

```sh
# Bash / Git Bash: choose one unused version.
VERSION=vX.Y.Z-rc.1
git checkout main
git pull --ff-only
git tag "$VERSION"
git push origin "$VERSION"
```

Replace `vX.Y.Z-rc.1` with an actual version: `vMAJOR.MINOR.PATCH-rc.N` for a release candidate
or `vMAJOR.MINOR.PATCH` for stable. Stable versions must be newer than the previous stable tag.

The [release workflow](../.github/workflows/release.yaml) validates the tag, runs CI, publishes both images for amd64
and arm64, and creates release notes with digests and pull commands. Only stable releases update `latest`.
Each release attaches an SPDX SBOM per image and platform, such as `allure-portal-hub-ci-arm64.spdx.json`.
Tags must point to commits in `main` history. Releases run one at a time.

## If it fails

- **Tag validation failed:** correct the version or commit. If no release or images were published, remove the rejected
  tag with `git push --delete origin "$VERSION"` and `git tag -d "$VERSION"`, then tag again.
- **CI, build or release creation failed:** rerun the failed jobs in Actions. A retry may republish the same commit's
  images; an existing release or another commit's image tag is never overwritten.

## Check the published images

Before using a release in a deployment, check that it contains both image pull commands.
Then [sign in to GHCR](deployment.md#use-released-images), confirm each image lists `linux/amd64` and `linux/arm64`,
and run the container suite on the pulled images without rebuilding them:

```sh
# Bash / Git Bash, from this checkout after npm ci; VERSION as above.
docker buildx imagetools inspect "ghcr.io/jah118/allure-portal-hub:$VERSION"
docker buildx imagetools inspect "ghcr.io/jah118/allure-portal-hub-ci:$VERSION"
PORTAL_IMAGE="ghcr.io/jah118/allure-portal-hub:$VERSION" \
  PUBLISHER_IMAGE="ghcr.io/jah118/allure-portal-hub-ci:$VERSION" npm run test:containers
```

## SBOM and provenance

Each image also carries its SBOM and build provenance as BuildKit attestations: the SBOM lists the Go modules or npm
packages and the OS packages, and the provenance records the exact base images the build used. Read them from GHCR:

```sh
# Bash / Git Bash, signed in to GHCR; VERSION as above.
IMAGE="ghcr.io/jah118/allure-portal-hub:$VERSION"
docker buildx imagetools inspect "$IMAGE" --format '{{ json (index .SBOM "linux/amd64").SPDX }}' > sbom.spdx.json
docker buildx imagetools inspect "$IMAGE" --format '{{ json (index .Provenance "linux/amd64") }}'
```

GitHub artifact attestations (`gh attestation verify`) are not published: GitHub offers them only for public repositories
on this plan.
