# Releasing

Push one new version tag from an up-to-date `main`. The workflow creates the GitHub release;
do not create a release manually first.

```sh
# Bash / Git Bash: choose one unused version.
VERSION=vX.Y.Z-rc.1
git checkout main
git pull --ff-only
git tag -a "$VERSION"   # opens an editor for the release highlights
git push origin "$VERSION"
```

The annotated tag message becomes the **Highlights** section of the release notes, above the generated change list.
Summarize the major user-facing changes and what an upgrade needs (new settings, migrations, breaking changes),
or say that no action is needed. Also name any fixed vulnerability by its advisory or CVE id.
Stable tags must have a message; release candidates may skip it. Signed tags (`git tag -s`) work too.

Replace `vX.Y.Z-rc.1` with an actual version: `vMAJOR.MINOR.PATCH-rc.N` for a release candidate
or `vMAJOR.MINOR.PATCH` for stable. Stable versions must be newer than the previous stable tag.

The [release workflow](../.github/workflows/release.yaml) validates the tag, runs CI, publishes both images for amd64
and arm64, and creates release notes with digests and pull commands. Only stable releases update `latest`.
Tags must point to commits in `main` history. Releases run one at a time.

## If it fails

- **Tag validation failed:** correct the version, commit, or missing tag message. If no release or images were published, remove the rejected
  tag with `git push --delete origin "$VERSION"` and `git tag -d "$VERSION"`, then tag again.
- **CI, build or release creation failed:** rerun the failed jobs in Actions. A retry may republish the same commit's
  images; an existing release or another commit's image tag is never overwritten.

## Check the published images

Before using a release in a deployment, check that it contains both image pull commands.
Then confirm each image lists `linux/amd64` and `linux/arm64`,
and run the container suite on the pulled images without rebuilding them:

```sh
# Bash / Git Bash, from this checkout after npm ci; VERSION as above.
docker buildx imagetools inspect "ghcr.io/jah118/allure-portal-hub:$VERSION"
docker buildx imagetools inspect "ghcr.io/jah118/allure-portal-hub-ci:$VERSION"
PORTAL_IMAGE="ghcr.io/jah118/allure-portal-hub:$VERSION" \
  PUBLISHER_IMAGE="ghcr.io/jah118/allure-portal-hub-ci:$VERSION" npm run test:containers
```
