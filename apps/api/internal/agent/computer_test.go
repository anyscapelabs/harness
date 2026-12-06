package agent

import "testing"

func TestValidateStage(t *testing.T) {
	const file = "input.csv"

	valid := []struct {
		name   string
		stage  string
		first  bool
		expect []string
	}{
		{"head", "head -n 50", true, []string{"/usr/bin/head", "-n", "50", file}},
		{"grep pattern", `grep -in 'price drop'`, true, []string{"/usr/bin/grep", "-i", "-n", "price drop", file}},
		{"cut concat", "cut -d, -f2", true, []string{"/usr/bin/cut", "-d", ",", "-f", "2", file}},
		{"pipeline tail", "sort -u", false, []string{"/usr/bin/sort", "-u"}},
		{"explicit file", "wc -l input.csv", true, []string{"/usr/bin/wc", "-l", file}},
		{"tr set", `tr -d '\r'`, false, []string{"/usr/bin/tr", "-d", `\r`}},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			argv, err := validateStage(tc.stage, file, tc.first)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(argv) != len(tc.expect) {
				t.Fatalf("argv = %v, want %v", argv, tc.expect)
			}
			for i := range argv {
				if argv[i] != tc.expect[i] {
					t.Fatalf("argv = %v, want %v", argv, tc.expect)
				}
			}
		})
	}

	blocked := []struct {
		name  string
		stage string
	}{
		{"unknown binary", "python3 -c 'print(1)'"},
		{"disallowed flag", "grep -f secrets.txt"},
		{"path traversal", "head -n 5 ../../etc/passwd"},
		{"absolute path", "cat /etc/passwd"},
		{"other file", "head -n 5 other.csv"},
		{"double dash", "head -- -n"},
	}
	for _, tc := range blocked {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validateStage(tc.stage, file, true); err == nil {
				t.Fatalf("expected %q to be rejected", tc.stage)
			}
		})
	}
}

func TestSplitPipeline(t *testing.T) {
	stages := splitPipeline(`cut -d, -f1 'input.csv' | sort | uniq -c`)
	if len(stages) != 3 {
		t.Fatalf("expected 3 stages, got %d: %v", len(stages), stages)
	}
	if stages[0] != `cut -d, -f1 'input.csv'` {
		t.Fatalf("first stage mangled: %q", stages[0])
	}
	if got := splitPipeline(`grep 'a|b' input.csv`); len(got) != 1 {
		t.Fatalf("quoted pipe was split: %v", got)
	}
}

func TestSplitStageTokens(t *testing.T) {
	tokens := splitStageTokens(`grep -in "new york" input.csv`)
	if len(tokens) != 4 || tokens[2] != "new york" {
		t.Fatalf("tokens = %v", tokens)
	}
}
