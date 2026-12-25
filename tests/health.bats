#!/usr/bin/env bats
# scripts/health.sh end to end, with the pinned tools, on a fixture repo
# built here with a scripted history: known dead code, a duplicate, a
# hotspot whose package is weakly tested, a coupled pair, history older
# than the window, a deleted file, and a repo command of its own. jq reads
# the report, independently of the Go that wrote it.

# commit DAYS_AGO MESSAGE: commits everything, dated DAYS_AGO days back.
commit() {
  local when
  when="$(date -d "$1 days ago" -R)"
  git add -A
  GIT_AUTHOR_DATE="${when}" GIT_COMMITTER_DATE="${when}" git commit -q -m "$2"
}

# The fixture's Go. hot.go's branching is what makes it complex, and each
# commit to it adds a line, so each counts.
write_fixture() {
  mkdir -p cmd/app pkg/dup pkg/hot web tools quality_baseline
  printf 'module example.com/fixture\n\ngo 1.21\n' > go.mod
  cat > cmd/app/main.go << 'EOF'
package main

import (
	"fmt"

	"example.com/fixture/pkg/dup"
	"example.com/fixture/pkg/hot"
)

func main() {
	fmt.Println(dup.Left([]int{1, 2}), dup.Right([]int{3}), hot.Grade(3, 4))
}

func neverCalled() int { return 42 }
EOF
  for side in Left Right; do
    cat > "pkg/dup/${side,,}.go" << EOF
package dup

// ${side} sums the evens and counts the odds, as its twin does.
func ${side}(xs []int) int {
	total, odd := 0, 0
	for i, x := range xs {
		if x%2 == 0 {
			total += x * i
		} else if x > 10 {
			odd += x - i
		} else {
			odd++
		}
		if total > 1000 {
			total = total / 2
		}
	}
	for odd > 0 {
		total += odd
		odd--
	}
	switch {
	case total < 0:
		return -total
	case total > 100:
		return total - 100
	}
	return total + odd
}
EOF
  done
  cat > pkg/hot/hot.go << 'EOF'
package hot

// Grade is the fixture's hotspot.
func Grade(a, b int) int {
	n := 0
	for i := 0; i < a; i++ {
		if i%2 == 0 && b > 1 {
			for j := 0; j < b; j++ {
				if j > i || j == 3 {
					n++
				} else if j < 0 {
					n--
				}
			}
		}
	}
	return n
}
EOF
  printf 'package hot\n\nconst Version = 0\n' > pkg/hot/version.go
  printf '# Per-package statement coverage (percent).\n\n./pkg/dup 95.0\n./pkg/hot 40.0\ntotal 70.0\n' > quality_baseline/coverage.txt
  # A repo's own collector, as a TypeScript frontend's would be.
  cat > tools/web-health.sh << 'EOF'
#!/usr/bin/env bash
cat << 'JSON'
{"tool": "knip", "findings": [
  {"kind": "dead_code", "file": "web/app.ts", "line": 2, "symbol": "unusedExport", "message": "unused export"},
  {"kind": "complexity", "file": "web/app.ts", "line": 1, "symbol": "render", "score": 9}
]}
JSON
EOF
  printf 'GOQUALITY_HEALTH_COMMANDS="tools/web-health.sh"\n' > goquality.env
  printf 'export function render() {}\nexport function unusedExport() {}\n' > web/app.ts
  printf 'gone\n' > gone.txt
  printf 'old\n' > old.txt
}

setup_file() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  export GQ
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  export GIT_AUTHOR_NAME=fixture GIT_AUTHOR_EMAIL=fixture@example.com
  export GIT_COMMITTER_NAME=fixture GIT_COMMITTER_EMAIL=fixture@example.com
  export FIXTURE="${BATS_FILE_TMPDIR}/fixture"
  mkdir -p "${FIXTURE}"
  cd "${FIXTURE}"
  git init -q -b main
  write_fixture
  commit 200 "start"
  # Only outside the window: it must not count.
  for i in 1 2 3 4 5 6; do
    echo "old ${i}" >> old.txt
    commit 150 "old ${i}"
  done
  # In the window: hot.go and version.go change together five times, a
  # second author among them.
  for i in 1 2 3 4 5; do
    echo "// change ${i}" >> pkg/hot/hot.go
    echo "// change ${i}" >> pkg/hot/version.go
    echo "// change ${i}" >> web/app.ts
    echo "${i}" >> gone.txt
    if ((i == 3)); then
      GIT_AUTHOR_EMAIL=other@example.com commit $((40 - i)) "hot ${i}"
    else
      commit $((40 - i)) "hot ${i}"
    fi
  done
  git rm -q gone.txt
  commit 10 "drop gone.txt"
  bash "${GQ}/scripts/health.sh" --out "${BATS_FILE_TMPDIR}/report" > "${BATS_FILE_TMPDIR}/run.log" 2>&1 ||
    echo "$?" > "${BATS_FILE_TMPDIR}/status"
  export REPORT="${BATS_FILE_TMPDIR}/report/health.json"
}

setup() {
  cd "${FIXTURE}"
}

# q FILTER: jq over the shared report, which must hold.
q() {
  jq -e "$1" "${REPORT}" > /dev/null || {
    echo "not true of the report: $1" >&2
    return 1
  }
}

@test "the fixture's run succeeds and writes both files" {
  cat "${BATS_FILE_TMPDIR}/run.log" >&2
  [[ ! -f "${BATS_FILE_TMPDIR}/status" ]]
  [[ -s "${BATS_FILE_TMPDIR}/report/health.md" ]]
  q '.schema_version == 1 and .window_days == 90 and .errors == []'
  q ".head == \"$(git rev-parse HEAD)\""
}

@test "dead code: deadcode and staticcheck both find neverCalled" {
  q '[.dead_code[] | select(.tool == "deadcode" and .file == "cmd/app/main.go" and .symbol == "example.com/fixture/cmd/app.neverCalled")] | length == 1'
  q '[.dead_code[] | select(.tool == "staticcheck" and .file == "cmd/app/main.go" and (.message | test("^U1000: func neverCalled is unused")))] | length == 1'
  # The reachable code isn't listed.
  q '[.dead_code[] | select(.file | startswith("pkg/"))] | length == 0'
}

@test "duplication: dupl finds the twins in pkg/dup" {
  q '[.duplication[] | select(.tool == "dupl") | [.clones[].file] | sort] | index([["pkg/dup/left.go", "pkg/dup/right.go"]]) != null'
}

@test "complexity: every function that scores is listed, not only those over the lint limit" {
  q '[.complexity[] | select(.tool == "gocognit") | .name] | index("hot.Grade") != null and index("dup.Left") != null'
  q '[.complexity[] | select(.name == "dup.Left")][0].complexity < 20'
}

@test "churn covers the window only, and files still in the tree" {
  q '[.churn[] | select(.file == "pkg/hot/hot.go")][0] | .commits == 5 and .lines_added == 5 and .lines_deleted == 0 and .authors == 2'
  q '[.churn[] | select(.file == "old.txt" or .file == "gone.txt")] | length == 0'
}

@test "the hotspot ranks first, and a repo command's complexity makes a hotspot too" {
  q '.hotspots[0].file == "pkg/hot/hot.go" and .hotspots[0].commits == 5 and .hotspots[0].score == 5 * .hotspots[0].complexity'
  q '[.hotspots[] | select(.file == "web/app.ts")][0] | .complexity == 9 and .score == 45'
}

@test "change coupling finds the pair that always changes together" {
  q '[.coupling[] | select(.a == "pkg/hot/hot.go" and .b == "pkg/hot/version.go")][0] | .shared_commits == 5 and .degree == 1'
}

@test "test strength comes from the baseline, dated by its commit" {
  q '[.test_strength[] | select(.package == "./pkg/hot")][0] | .coverage == 40 and .mutation == null'
  q ".test_sources == [{\"kind\": \"coverage\", \"file\": \"quality_baseline/coverage.txt\", \"updated\": \"$(git log -1 --format=%cI -- quality_baseline/coverage.txt)\"}]"
}

@test "weak tests: the hot package's files are ranked, the well-tested one's aren't" {
  q '.weak_tests[0] | .file == "pkg/hot/hot.go" and .package == "./pkg/hot" and .commits == 5 and .score == 3'
  q '[.weak_tests[] | select(.package == "./pkg/dup")] | length == 0'
}

@test "a repo command's findings join the report" {
  q '[.dead_code[] | select(.tool == "knip" and .file == "web/app.ts" and .symbol == "unusedExport")] | length == 1'
  q '[.complexity[] | select(.tool == "knip" and .name == "render")] | length == 1'
}

@test "the summary leads with the hotspot and lists the findings" {
  md="${BATS_FILE_TMPDIR}/report/health.md"
  grep -qF '| `pkg/hot/hot.go` | 5 |' "${md}"
  grep -qF 'neverCalled' "${md}"
  grep -qF '`pkg/dup/left.go:' "${md}"
}

@test "the summary names a package with coverage and no mutation score" {
  md="${BATS_FILE_TMPDIR}/report/health.md"
  sed -n '/^## Not mutation-tested$/,/^## /p' "${md}" | grep -qF -- '- `./pkg/hot`: coverage 40.0%'
}

@test "a baseline changed since its last commit is dated uncommitted" {
  cp -r "${FIXTURE}" "${BATS_TEST_TMPDIR}/repo"
  cd "${BATS_TEST_TMPDIR}/repo"
  echo "./pkg/dup 96.0" >> quality_baseline/coverage.txt
  run bash "${GQ}/scripts/health.sh" --out out
  [[ "${status}" -eq 0 ]]
  jq -e '.test_sources[0].updated == "uncommitted"' out/health.json
}

@test "a broken repo command is reported, and the rest of the report still written" {
  cp -r "${FIXTURE}" "${BATS_TEST_TMPDIR}/repo"
  cd "${BATS_TEST_TMPDIR}/repo"
  printf 'echo "knip: no such thing" >&2\nexit 3\n' > tools/web-health.sh
  run bash "${GQ}/scripts/health.sh" --out out
  [[ "${status}" -eq 1 ]]
  jq -e '.errors | length == 1 and (.[0] | test("^tools/web-health.sh failed: knip: no such thing"))' out/health.json
  jq -e '.hotspots[0].file == "pkg/hot/hot.go"' out/health.json
  grep -qF '**Incomplete:**' out/health.md
}

@test "output that breaks the contract is reported, not taken" {
  cp -r "${FIXTURE}" "${BATS_TEST_TMPDIR}/repo"
  cd "${BATS_TEST_TMPDIR}/repo"
  printf 'echo "{\\"tool\\": \\"x\\", \\"findings\\": [{\\"kind\\": \\"smell\\", \\"file\\": \\"a\\"}]}"\n' > tools/web-health.sh
  run bash "${GQ}/scripts/health.sh" --out out
  [[ "${status}" -eq 1 ]]
  jq -e '.errors | length == 1 and (.[0] | test("unknown kind \"smell\""))' out/health.json
}

@test "a clean repo reports no dead code and no duplicates" {
  cp -r "${FIXTURE}" "${BATS_TEST_TMPDIR}/repo"
  cd "${BATS_TEST_TMPDIR}/repo"
  sed -i '/neverCalled/d' cmd/app/main.go
  rm pkg/dup/right.go
  sed -i 's/, dup.Right(\[\]int{3})//' cmd/app/main.go
  printf 'GOQUALITY_HEALTH_COMMANDS=\n' > goquality.env
  run bash "${GQ}/scripts/health.sh" --out out --window-days 30
  [[ "${status}" -eq 0 ]]
  jq -e '.dead_code == [] and .duplication == [] and .window_days == 30' out/health.json
}

@test "the default report directory ignores itself, and a named one doesn't" {
  cp -r "${FIXTURE}" "${BATS_TEST_TMPDIR}/repo"
  cd "${BATS_TEST_TMPDIR}/repo"
  run bash "${GQ}/scripts/health.sh"
  [[ "${status}" -eq 0 ]]
  [[ -s health-report/health.json ]]
  [[ -z "$(git status --porcelain)" ]]
  run bash "${GQ}/scripts/health.sh" --out named
  [[ "${status}" -eq 0 ]]
  [[ ! -e named/.gitignore ]]
}

@test "the window must be a whole number of days" {
  run bash "${GQ}/scripts/health.sh" --window-days 0
  [[ "${status}" -eq 2 ]]
  run bash "${GQ}/scripts/health.sh" --window-days 9x
  [[ "${status}" -eq 2 ]]
  run bash "${GQ}/scripts/health.sh" --bogus
  [[ "${status}" -eq 2 ]]
}
