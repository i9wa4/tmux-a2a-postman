# Release Process

## 1. Release Steps

Release and skill-publish commands require an explicit release request from the
user at the time of execution. Do not infer release intent from PR work, skill
validation, Waza readiness, or review follow-up. In those cases, stop at normal
branch publication plus validation commands such as `nix run '.#skill-check'`
or `gh skill publish dist/skills --dry-run`.

1. Commit all changes to main branch

2. Run local pre-release checks:

   ```bash
   nix flake check
   nix build
   nix run '.#skill-check'
   nix develop .#cd --command goreleaser check
   ```

3. From the reviewed release commit, create and push only its annotated tag
   (must match `v[0-9]*`). Confirm `HEAD` and the freshly fetched
   `FETCH_HEAD` both match that commit before tagging:

   ```bash
   git fetch origin main &&
     test "$(git rev-parse HEAD)" = "$(git rev-parse FETCH_HEAD)" &&
     git tag -a vX.Y.Z -m vX.Y.Z &&
     git push --no-follow-tags origin refs/tags/vX.Y.Z:refs/tags/vX.Y.Z
   ```

4. GitHub Actions validates the skills with `nix run '.#skill-check'`

5. GoReleaser creates the GitHub Release and uploads binary archives and
   checksums

Do not run `gh skill publish --tag` from the tag-push workflow. That command
owns tag and release creation, so it fails when the pushed release tag already
exists. The tag-push release path validates the seven generated
`dist/skills/*/SKILL.md` entries with `gh skill publish dist/skills --dry-run`;
the published Git tag and GitHub Release are
enough for `gh skill install` to resolve versions.

## 2. Version Behavior

- Tag must match `v[0-9]*` pattern (e.g., v0.2.0, v1.0.0)
- Nix builds, local or from GitHub, show `git-abc1234` (the commit's short
  hash). The flake would show `vX.Y.Z` only if Nix gave it `self.ref` as a
  version tag, and Nix does not for a tag URL: evaluating the v0.15.0 tag with
  Nix 2.35.6 gave no `self.ref` and the version `git-5b4cc12` both for
  `github:i9wa4/tmux-panepals/v0.15.0` and for
  `git+https://github.com/i9wa4/tmux-panepals?ref=refs/tags/v0.15.0`
- GoReleaser release archives from GitHub show `vX.Y.Z` via the `{{.Tag}}`
  ldflag

## 3. Tag Ruleset

Release tags are expected to be immutable after publication. Configure a GitHub
tag ruleset for `v*` with:

- `Restrict updates`: enabled
- `Restrict deletions`: enabled
- `Restrict creations`: disabled unless tag creators are explicitly listed as
  bypass actors

## 4. Manual Release Trigger

The release workflow can be run manually from the
[Actions tab](https://github.com/i9wa4/tmux-panepals/actions/workflows/release.yml).
Manual runs validate skills and run GoReleaser, but they do not publish skills
because no tag ref is present.

## 5. Verify Release

Check [Releases page](https://github.com/i9wa4/tmux-panepals/releases) for
completion. A successful release has:

- skills validated by `nix run '.#skill-check'`
- GoReleaser archives for darwin/linux amd64/arm64
- `checksums.txt`

After release, confirm install discovery works:

```bash
gh skill preview i9wa4/panepals panepals-send-message@vX.Y.Z
```
