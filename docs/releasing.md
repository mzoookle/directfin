# Release engineering

The workflows derive the image name from the actual GitHub repository. Stage in a private repository first. Adding these files does not create a repository or publish artifacts.

1. Create an empty GitHub repository. Import the source, review `git status` for secrets and private library data, and push `main` without tags. Enable Actions, review permissions, and protect `main` with required CI checks.
2. Verify CI and the Go vulnerability scan. Enable GitHub CodeQL and dependency review where available (not included in these initial workflows). Review and pin third-party actions to verified full commit SHAs and the Go image to a vetted digest before stable distribution. The current workflows use action major tags and a supported Go branch.
3. Tag the tested commit `v1.0.0-rc.1` and push the tag. The release workflow checks CI and govulncheck before publishing the binary and matching source archives with SHA-256 checksums. It then builds and pushes AMD64/ARM64 images to GHCR. RC tags do not update `latest`. GitHub Actions uses `GITHUB_TOKEN`; no separate registry password is necessary. Keep a private package private until corresponding source is accessible.
4. Verify checksums, inspect OCI source/revision labels and manifest, scan the actual images, and smoke-test both architectures. Enable private vulnerability reporting and review all distribution rights before public release. Hosted workflows and container builds have not been executed in the development sandbox.
5. When all gates pass, update release-version reporting to the final version, tag the reviewed commit `v1.0.0`, and push. Stable tags publish exact, minor, major and latest tags. Only push increasing stable versions: aliases move on every stable tag. No automatic edge publishing is enabled. If the container job fails after release creation, rerun only failed jobs. Do not retag different source as the same version.

See [source availability](source-availability.md) for AGPL distribution and hosted-fork requirements. Repository settings and package visibility require maintainer action.
