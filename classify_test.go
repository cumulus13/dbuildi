package main

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		line  string
		level string
		fatal bool
	}{
		// --- package / module / CLI names containing a level word: MUST be info ---
		{"#5 0.345 Collecting error-handler==1.0", "info", false},
		{"Unpacking libwarning-perl (1.2) ...", "info", false},
		{"Setting up python3-debug (3.11.2-1) ...", "info", false},
		{"Get:5 http://deb.debian.org/debian/pool/main/libe/liberror-perl_0.17.deb", "info", false},
		{"docker.io/library/error_handler:latest", "info", false},
		{"ENV DEBUG=1", "info", false},
		{"--log-level=debug --opt", "info", false},
		{"#8 0.2 Requirement already satisfied: pytest-error in /usr/lib", "info", false},
		{"Found 0 errors", "info", false},
		{"Errors: 0, Warnings: 0", "info", false},
		{"#6 [internal] load metadata for docker.io/library/python:3.10", "info", false},
		// --- real levels ---
		{"#7 0.5 npm ERR! code E404", "error", false},
		{"#7 0.5 npm WARN deprecated foo@1.0: no longer supported", "warning", false},
		{"#7 0.5 E: Unable to locate package foo", "error", false},
		{"src/main.c:12:5: error: expected ';'", "error", false},
		{"src/main.c:12:5: warning: unused variable 'x'", "warning", false},
		{"2024/01/01 12:00:00 [error] 29#29: boom", "error", false},
		{`level=debug msg="x"`, "debug", false},
		{`{"level":"warn","msg":"x"}`, "warning", false},
		{"ModuleNotFoundError: No module named 'x'", "error", false},
		{"DeprecationWarning: foo is deprecated", "warning", false},
		{"WARNING: Running pip as the 'root' user", "warning", false},
		{"bash: foo: command not found", "error", false},
		{"FAILED tests/test_x.py::test_a - assert 1 == 2", "failed", false},
		{"Failed to fetch http://x/y", "failed", false},
		{"error[E0425]: cannot find value `x`", "error", false},
		{"DEBUG starting worker", "debug", false},
		// --- Docker status ---
		{"#9 CACHED", "cached", false},
		{"---> Using cache", "cached", false},
		{"Successfully built abc123", "success", false},
		{"#12 writing image sha256:abcd done", "success", false},
		// --- fatal: only Docker's own messages, never RUN output ---
		{"ERROR: failed to solve: process \"/bin/sh -c x\" did not complete successfully: exit code: 1", "error", true},
		{"#5 ERROR: process \"/bin/sh -c x\" did not complete successfully: exit code: 1", "error", true},
		{"The command '/bin/sh -c x' returned a non-zero code: 1", "error", true},
		{"#5 0.3 failed to solve the equation", "failed", false}, // RUN output: colored, but NOT fatal
		{"#5 0.3 process did not complete successfully", "info", false},
	}
	for _, c := range cases {
		got := Classify(c.line)
		want := c.level
		if got.Level != want || got.Fatal != c.fatal {
			t.Errorf("Classify(%q) = %v, want %s(fatal=%v)", c.line, got, want, c.fatal)
		}
	}
}

func TestMatchStep(t *testing.T) {
	cases := []struct {
		line       string
		stage      string
		cur, total int
		hint       string
	}{
		{"Step 1/5 : FROM python:3.10", "", 1, 5, ""},
		{"#4 [2/5] RUN pip install x", "", 2, 5, ""},
		{"#4 [builder 2/5] RUN pip install x", "builder", 2, 5, ""},
		{"#4 [linux/amd64 stage-1 3/4] COPY . .", "linux/amd64 stage-1", 3, 4, ""},
		{" => [2/8] RUN npm ci", "", 2, 8, ""},
		{" => CACHED [2/8] RUN npm ci", "", 2, 8, "cached"},
		{" => ERROR [builder 4/6] RUN npm ci", "builder", 4, 6, "error"},
	}
	for _, c := range cases {
		s := MatchStep(c.line)
		if s == nil || s.Stage != c.stage || s.Cur != c.cur || s.Total != c.total || s.Hint != c.hint {
			t.Errorf("MatchStep(%q) = %+v", c.line, s)
		}
	}
	for _, l := range []string{"#6 [internal] load metadata", "Collecting foo", "#5 0.3 step 1/2 done"} {
		if MatchStep(l) != nil {
			t.Errorf("MatchStep(%q) harus nil", l)
		}
	}
}

func TestTrackerMultiStage(t *testing.T) {
	tr := NewTracker()
	tr.Update(MatchStep("#2 [builder 1/3] FROM x"))
	tr.Update(MatchStep("#3 [builder 2/3] RUN y"))
	d, tot, _ := tr.Update(MatchStep("#4 [stage-1 1/2] FROM z"))
	if d != 3 || tot != 5 {
		t.Fatalf("got %d/%d, want 3/5", d, tot)
	}
	if got := tr.Label("3"); got != "[builder 2/3]" {
		t.Fatalf("label = %s", got)
	}
}
