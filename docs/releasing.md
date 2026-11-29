# Releasing

A release is a git tag `vX.Y.Z` on `main`. Pushing the tag starts [.github/workflows/release.yml](../.github/workflows/release.yml), which:

1. runs the CI workflow and checks that `CHANGELOG.md` has a section `## [X.Y.Z]`;
2. builds the image for `linux/amd64` and `linux/arm64` and pushes it to `ghcr.io/bhuaysan/downstream` as `X.Y.Z` and `latest`;
3. creates the GitHub release with that changelog section as its notes.

The release does not keep its own test job. It calls [.github/workflows/ci.yml](../.github/workflows/ci.yml), the same workflow that runs on every branch push and pull request: `make test`, `make lint` and `make build` in a `golang:*-trixie` container with the image's `par2`, `unrar` and `7z`. A tag that is green in CI on `main` should therefore pass this step too.

The version comes from the tag alone. Nothing in the code needs a bump: the workflow passes the tag to the image build as `VERSION`, and `downstream --version` prints it.

A tag with a suffix (`v0.2.0-rc1`) becomes a pre-release: the image gets only the `0.2.0-rc1` tag, not `latest`, and the GitHub release is marked as pre-release. It needs its own changelog section, `## [0.2.0-rc1]`, or the `changelog` job fails.

## Steps

1. On the release branch, add the new section to `CHANGELOG.md` with today's date and a link line at the bottom. Merge into `main` as usual (see CLAUDE.md, "Git workflow").
2. Check locally that the image builds and the container test passes:

   ```sh
   make docker
   make e2e
   ```

3. Tag `main` and push both:

   ```sh
   git switch main
   git tag -a vX.Y.Z -m "Downstream X.Y.Z"
   git push origin main
   git push origin vX.Y.Z
   ```

4. Watch the run under **Actions → release**.
   - If `ci`, `changelog` or `image` fails before the image is pushed, fix it on `main`, delete the tag (`git tag -d vX.Y.Z`, `git push origin :refs/tags/vX.Y.Z`) and tag again.
   - If only `release` failed, the image is out: fix the cause and use **Re-run failed jobs**.
   - Once an image is pushed, don't reuse the version. Release the next patch version instead.
5. First release only: GHCR creates the package as private. Open it on GitHub (profile → **Packages** → `downstream` → **Package settings**) and set the visibility to **Public**, or `docker pull` asks for a login. The image's `org.opencontainers.image.source` label links the package to this repository.
6. Check the result:

   ```sh
   docker pull ghcr.io/bhuaysan/downstream:X.Y.Z
   docker run --rm ghcr.io/bhuaysan/downstream:X.Y.Z --version
   ```

