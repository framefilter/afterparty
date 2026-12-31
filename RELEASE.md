# Release steps

How Afterparty releases are made. The signing key stays offline: CI never holds it and never signs (FORK_NOTES.md,
"No signing in CI"). Finished versions are releases with a tag `vX.Y.Z` in `https://github.com/framefilter/afterparty`; test
versions replace each other in the release `beta`. Speakers fetch both by themselves.

1. **Version.** Packages take their version from `git describe` (`tools/make-release.sh`); a speaker installs only a
   higher version. For a named release, tag the commit (`git tag vX.Y.Z`).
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
7. **Channel**: `tools/make-channel.sh --channel stable|beta --base-url <package address> --key
   <secret key file> --after <published manifest.json> <packages>`, then upload `manifest.json` and its `.sig`. The
   channel only moves forward and only across the bridge release (FORK_NOTES.md, "Signature header"). A finished version
   goes to both channels (`tools/publish-beta.sh` without `--upload` for beta), so speakers on beta get it too.
8. **CI**, if Actions are switched on for the repository (they are not at present): a tag `v*` starts `.github/workflows/release.yml`, which runs the checks, builds and
   creates a draft release without `.sig` files. Sign the downloaded packages offline (`tools/sign-release.sh --key
   <secret key file> <packages>`), upload the `.sig` files (`gh release upload`) and publish the draft.

`scripts/release-notes.sh` came with the original project; it reads the sections of `CHANGELOG.md`.

## Publishing to the repository

The published `main` starts with the original project's history up to its tag `v1.0.4` (here commit 5cd3dc0; rewritten
once, before the first release, to take out the flashing tools), followed by Afterparty's changes as readable commits (README, "Where this comes from"). That history is only ever
extended: no squash, no force push, no rewritten commits.

1. **Work** on a branch from the published `main` (remote `origin`: this repository's address from the README;
   fetch and push with gh's login as credential helper, as below). Commit as the identity in `tools/leak-check.allow`
   with times in `+0000` (for example `TZ=UTC git commit`), and write the messages for the public: what changed and
   why, nothing about machines, homes or people, and the `Co-Authored-By` line where an assistant helped.
2. **Check** before pushing: `bash tools/leak-check.sh` and `bash tools/leak-check.sh --history origin/main..HEAD`
   with the private pattern files, then both again with `LEAK_PATTERNS_FILE=/dev/null` (as CI runs it). All four find
   nothing. `tools/ci-local.sh` passes.
3. **Push**, fast-forward only (gh's login as credential helper):
   `git -c credential.helper= -c 'credential.helper=!gh auth git-credential' push origin HEAD:main`.
   Never `--force` or a `+` refspec; a rejected push means the branch was not based on the current `main`.
4. **Work from a private branch** whose own history is not fit to publish goes on top as one new commit with that
   branch's tree: `bash tools/build-publish-branch.sh --onto origin/main --branch <name> --from <private branch>
   --message "<subject>"$'\n\n'"<body>"`. The script uses the allowed identity and `+0000`, checks the new commit with
   the private pattern files and resets the branch on a finding; then check and push as above.

**Versions.** Packages take their version from `git describe` (release step 1), which counts the commits since the last
`v*` tag. The releases up to release 8 were built from a longer working history (`v1.0.4-2xx`), so an untagged build
from the published history counted lower and speakers with those builds refuse it as older. `v1.1.0` is above all of them.
