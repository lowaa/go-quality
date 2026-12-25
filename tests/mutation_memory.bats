#!/usr/bin/env bats
# scripts/mutation.sh's memory limit, with the real gremlins and ratchet: the
# stubs in mutation.bats can't show that gremlins ends a mutant, or what its
# report then says.

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  repo="${BATS_TEST_TMPDIR}/repo"
  mkdir -p "${repo}/grow" "${repo}/mutation_baseline"
  cd "${repo}"
  printf 'module example.com/grow\n\ngo 1.21\n' > go.mod
  echo ./grow > mutation_baseline/packages.txt
  # i++ made i-- never gets to n, and appends without end. The other mutant,
  # != made ==, is killed.
  cat > grow/grow.go << 'EOF'
package grow

func Fill(n int) [][]byte {
	var out [][]byte
	for i := 0; i != n; i++ {
		b := make([]byte, 1<<20)
		for j := range b {
			b[j] = 1
		}
		out = append(out, b)
	}
	return out
}
EOF
  cat > grow/grow_test.go << 'EOF'
package grow

import "testing"

func TestFill(t *testing.T) {
	if len(Fill(2)) != 2 {
		t.Fatal("not 2")
	}
}
EOF
  export MUTATION_WORKERS=1
}

@test "a mutant that allocates without end is ended, and counts as caught" {
  export MUTATION_TEST_MEMORY=700M
  run bash "${GQ}/scripts/mutation.sh" --rebaseline
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == *"./grow: 1 mutants went over the memory limit (MUTATION_TEST_MEMORY), counted as caught"* ]]
  grep -Fx './grow 100.0' mutation_baseline/score.txt
}

@test "a limit the unmutated build is over fails the run, and says so" {
  # The only mutant, i++ made i--, spins without allocating: only the limit
  # can end it, and gremlins, which measures a few times a second, can't miss
  # it as it could a quick run.
  cat > grow/grow.go << 'EOF'
package grow

func Count(n int) int {
	i := 0
	for i != n { //nomutant:conditionals-negation the test would end at once
		i++
	}
	return i
}
EOF
  cat > grow/grow_test.go << 'EOF'
package grow

import "testing"

func TestCount(t *testing.T) {
	if Count(2) != 2 {
		t.Fatal("not 2")
	}
}
EOF
  export MUTATION_TEST_MEMORY=1M
  run bash "${GQ}/scripts/mutation.sh" --rebaseline
  echo "${output}"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == *"went over the memory limit"*"raise MUTATION_TEST_MEMORY"* ]]
  [[ ! -e mutation_baseline/score.txt ]]
}
