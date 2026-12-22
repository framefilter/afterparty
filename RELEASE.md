# Release steps

How Afterparty releases are made. The signing key stays offline: CI never holds it and never signs (FORK_NOTES.md,
"No signing in CI"). The fork's repository (`https://github.com/framefilter/afterparty`) is private and has no
releases yet, so packages go to the speakers with `scripts/rollout.sh`; steps 7 and 8 apply once it publishes
releases there.

1. **Version.** Packages take their version from `git describe` (`tools/make-release.sh`); a speaker installs only a
   higher version. For a named release, tag the commit (`git tag vX.Y.Z`). Bump `custom_components/afterparty/manifest.json`
   (`version`) with it.
2. **Notes.** A section `## [X.Y.Z] — YYYY-MM-DD` in `CHANGELOG.md` with `### English` and `### Deutsch` (lead, then
   New, Improved, Fixed, Note). Check with `scripts/release-notes.sh --check`.
3. **Checks.** `tools/ci-local.sh checks go scripts sendspin` ends with "CI (local): all passed" (the same jobs and
   image as GitHub's CI); `bash tools/leak-check.sh` finds nothing with the private pattern files (CI runs it without
   them, `LEAK_PATTERNS_FILE=/dev/null`). The tag then runs the same CI again on GitHub, without any cache (CI image
   rebuilt from the pinned sources, the prebuilt cross gcc checked against its pinned SHA-256; about 15 minutes and
   37 billed minutes), before the draft is created.
4. **Build and sign**, on the machine with the key: the programs (`./build.sh --no-tidal`, or the single
   `tools/build-*.sh`), then `tools/make-release.sh --key <secret key file>`. Result: `dist/afterparty-<version>-invoke.tar.gz`
   with `.sha256` and `.sig`.
5. **Verify.** `scripts/verify-release.sh "<public key>" <package> <package>.sig invoke` prints the version. Check the
   package also with the verifier of the release the speakers run now:
   `git archive <their commit> scripts/verify-release.sh src/relsign | tar -x -C <empty dir>`, then the same command
   there. A package the installed verifier refuses must not be rolled out (see "Signature header" in FORK_NOTES.md).
6. **Install.** `scripts/rollout.sh --package <absolute path> --key <ssh key> <speaker>`: it installs, then waits up to
   15 minutes for the speaker's confirmation (10 minutes without a failing service; otherwise it rolls back by
   itself). Write down how to go back before installing.
7. **Channel** (once published): `tools/make-channel.sh --channel stable|beta --base-url <package address> --key
   <secret key file> --after <published manifest.json> <packages>`, then upload `manifest.json` and its `.sig`. The
   channel only moves forward and only across the bridge release (FORK_NOTES.md, "Signature header").
8. **CI** (once published): a tag `v*` starts `.github/workflows/release.yml`, which runs the checks, builds and
   creates a draft release without `.sig` files. Sign the downloaded packages offline (`tools/sign-release.sh --key
   <secret key file> <packages>`), upload the `.sig` files (`gh release upload`) and publish the draft.

`scripts/release-notes.sh` came with the original project; it reads the sections of `CHANGELOG.md`.

## Publishing to the repository


3. **Push**, fast-forward only (gh's login as credential helper):
   `git -c credential.helper= -c 'credential.helper=!gh auth git-credential' push origin HEAD:main`.
   branch's tree: `bash tools/build-publish-branch.sh --onto origin/main --branch <name> --from <private branch>
   the private pattern files and resets the branch on a finding; then check and push as above.
