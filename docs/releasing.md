# Releasing

Push a version tag from an up-to-date `main` to release. Do not use **Draft a new release** on GitHub: the workflow
creates the release itself and fails if one already exists.

```sh
git checkout main && git pull
git tag v0.1.0-rc.1 && git push origin v0.1.0-rc.1   # prerelease
git tag v0.1.0 && git push origin v0.1.0             # stable
```

[The release workflow](../.github/workflows/release.yaml) accepts only `vMAJOR.MINOR.PATCH` and
`vMAJOR.MINOR.PATCH-rc.N` tags on commits in `main` history. It runs CI on the tagged commit, then builds and pushes
both images for linux/amd64 and linux/arm64 with OCI labels, provenance and SBOM attestations. After both images exist,
stable releases move `latest` and the workflow creates a GitHub release with generated notes, digests and pull
commands. Release candidates are prereleases and never move `latest`; stable tags must be newer than the previous
stable tag. Releases run one at a time.

## When a release fails

- **Validation rejected the tag** (bad format, not on `main`, not newer than the last stable tag): delete the tag, fix
  the cause, and tag again.

  ```sh
  git push --delete origin v0.1.0 && git tag -d v0.1.0
  ```

- **A later job failed** (CI, image build, release creation): re-run the failed jobs from the Actions tab. An existing
  release, or an image tag built from a different commit, is never overwritten; a retry of the same commit may
  republish its images.
