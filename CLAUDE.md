# go-quality

Shared quality tooling for the lowaa Go repos (`README.md`). Repos pin it in `tools/go.mod` and run `scripts/` through their own `test.sh`, `quality.sh`, `mutation.sh`, `scan.sh` and `health.sh`, copied from `template/` by `scripts/adopt.sh`.

- **Before pushing:** run `./test.sh`, `./quality.sh` and `./scan.sh`. Not `./mutation.sh`: it runs weekly (`README.md`).
- **Lint:** any finding fails. Fix it, or suppress that one place with the reason, in the tool's own syntax (`README.md`).
- **Coverage and mutation:** don't rebaseline to get past a regression. Rebaseline only deliberately, alone in its commit, saying why. After a coverage improvement, run `./quality.sh --prune`.
- **A change reaches every repo:** a new check or a tool bump can fail repos that pass today. Say so in the release notes.
- **Shell scripts in `scripts/` run from the module cache**, read-only and without their execute bit: run them as `bash <script>`, and write only to the calling repo or a temp directory.
