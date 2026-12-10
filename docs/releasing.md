# Release engineering

The official repository is `mzoookle/directfin`; workflows derive the GHCR image path from the actual repository. Keep development changes on branches and merge reviewed pull requests into `main` after required CI and Security checks pass.

## Before tagging

- Verify Go tests, race detector, vet, JavaScript tests and govulncheck. Review dependency updates, external Action commit pins and the multi-platform Go builder digest. CodeQL is configured separately in repository settings where available.
- Confirm the default branch is protected, release tags cannot be moved or deleted, and GitHub Actions has read-only default permissions. Release jobs explicitly request necessary write permissions. Keep workflow pins current.
- Review release notes, installation documentation, source and Git history for secrets, private media paths, caches and other unintended disclosures. Enable private vulnerability reporting where available.
- Use an increasing version; do not reuse an existing tag. The workflow injects the version into binaries and images automatically. No manual application version change is needed.

The optional catalog is published as a separate package (`ghcr.io/mzoookle/directfin-ytmusic-catalog`), using the same version/tag policy as Directfin. CI builds the reference sidecar, runs its offline mock tests and `pip check`; no runtime coupling or separate user credentials. Before tagging, build and scan the main and catalog images with a current Trivy database (OS and language packages), review HIGH/CRITICAL findings and record accepted risk if any. Repeat on the published architecture-specific images; the scans remain manual, not an automated security gate. Ensure the CA bundle fix is tracked, and check the release source archive includes the catalog source. The two GHCR publishing jobs are independent; if either fails, rerun the failed job rather than replacing the immutable release. Verify package visibility independently.

## Publish

For a new stable release, replace the example version below with the intended version. For prereleases use `vX.Y.Z-rc.N`. Tag only the reviewed, tested commit on `main`.

```sh
git switch main
git pull --ff-only
git status
git tag -a v1.0.0 -m "Directfin v1.0.0"
git push origin v1.0.0
```

The tag-triggered workflow runs CI and govulncheck, creates a GitHub release with binaries, matching corresponding-source archive and SHA-256 checksums, then publishes AMD64/ARM64 images to GHCR. Stable tags update exact, minor, major and `latest` image tags; prereleases update only their exact tag. Older stable tags must not be published out of order because aliases would move backward. The GitHub CLI creates a draft and uploads assets before publishing the release, which is compatible with immutable releases. GitHub release and GHCR publication are separate operations; a release may be visible before the image is ready. If only the container job fails, rerun the failed jobs rather than recreating an immutable release.

## Verify distribution

- Download the release archives and `SHA256SUMS`; run `sha256sum -c SHA256SUMS`.
- Inspect both the main and `directfin-ytmusic-catalog` image indexes and verify both Linux architectures, OCI source, license, revision and version labels. For public releases verify pulls from a clean unauthenticated client.
- Scan both published AMD64 and ARM64 images for each package with a current Trivy vulnerability database. Review all high/critical findings including Python transitive dependencies and OS packages, in conjunction with govulncheck; resolve or explicitly document any accepted risk. Image scanning is currently manual, not a release workflow gate.
- Execute `directfin --version` for both architectures on suitable hosts, then test startup, readiness, playback and metrics. Also start the matching catalog image on each architecture, check `/healthz` and a real authorized catalog search; manifest presence alone is not runtime validation.
- Check that the published source archive and license match the image revision. Ensure corresponding source is available to recipients. See [source availability](source-availability.md).

For the first public release, verify repository and GHCR visibility separately, enable available public security features (including CodeQL and private vulnerability reporting), and verify rule enforcement. Never include credentials or library files in release assets. Publish the announcement only after stable artifacts and image pulls pass the checks above.
