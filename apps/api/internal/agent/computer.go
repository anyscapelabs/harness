package agent

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// The computer sandbox lets the agent actually read files the owner uploaded
// (CSV, TXT, logs) by running read-only commands against a local copy. Every
// stage of a command is validated against an allowlist of harmless binaries
// and flags, executed without a shell, confined to a per-call temporary
// directory, and capped in time and output size. Commands never see paths
// outside the sandbox and never reach the network from the command itself.

const (
	computerTimeout      = 15 * time.Second
	maxComputerOutput    = 48 << 10
	maxSandboxFileBytes  = 32 << 20
	defaultPreviewRows   = 25
	maxPreviewRows       = 200
	maxCSVScanRows       = 200000
	sandboxFileBase      = "input"
	computerFetchTimeout = 30 * time.Second
)

type computerBinarySpec struct {
	path        string
	flags       map[string]bool // boolean flags allowed for this binary
	valueFlags  map[string]bool // flags that consume the next token as a value
	patternOK   bool            // allows one non-file operand (grep pattern)
	operandSets bool            // allows arbitrary non-file operands (tr sets)
}

func boolSet(values ...string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

// computerBinaries allowlists every binary the sandbox may run. All of them
// only read their input and write to stdout; none execute subprocesses or
// touch the network.
var computerBinaries = map[string]computerBinarySpec{
	"head":   {path: "/usr/bin/head", flags: boolSet("-q", "-v"), valueFlags: boolSet("-n", "-c")},
	"tail":   {path: "/usr/bin/tail", flags: boolSet("-q", "-v"), valueFlags: boolSet("-n", "-c")},
	"wc":     {path: "/usr/bin/wc", flags: boolSet("-l", "-w", "-c", "-m")},
	"cut":    {path: "/usr/bin/cut", flags: boolSet("-s"), valueFlags: boolSet("-d", "-f", "-c")},
	"sort":   {path: "/usr/bin/sort", flags: boolSet("-r", "-n", "-u", "-f", "-c", "-b")},
	"uniq":   {path: "/usr/bin/uniq", flags: boolSet("-c", "-d", "-u", "-i")},
	"grep":   {path: "/usr/bin/grep", flags: boolSet("-i", "-n", "-v", "-c", "-E", "-F", "-w", "-H", "-h"), patternOK: true},
	"tr":     {path: "/usr/bin/tr", flags: boolSet("-d", "-s", "-c"), operandSets: true},
	"column": {path: "/usr/bin/column", flags: boolSet("-t"), valueFlags: boolSet("-s")},
}

type computerRequest struct {
	File      string `json:"file"`
	Command   string `json:"command"`
	Op        string `json:"op"`
	Offset    int    `json:"offset"`
	Rows      int    `json:"rows"`
	Delim     string `json:"delimiter"`
	HasOffset bool   `json:"-"`
}

// runComputerTool handles the run_computer_command tool call: it materializes
// the uploaded file into a sandbox directory, then either runs the requested
// read-only command pipeline or performs a structured CSV read.
func (r *Runner) runComputerTool(ctx context.Context, tenantID string, args computerRequest) (string, bool) {
	if strings.TrimSpace(args.File) == "" {
		return `{"error":"file is required: pass the uploaded file URL from the conversation"}`, false
	}
	dir, fileName, cleanup, err := r.materializeSandboxFile(ctx, tenantID, strings.TrimSpace(args.File))
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error()), false
	}
	defer cleanup()

	command := strings.TrimSpace(args.Command)
	if command == "" {
		return csvStructuredRead(dir, fileName, args)
	}
	out, err := runSandboxPipeline(ctx, dir, command, fileName)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error()), false
	}
	if strings.TrimSpace(out) == "" {
		return fmt.Sprintf(`{"file":%q,"output":"","note":"the command produced no output; try another command or op=preview"}`, fileName), false
	}
	return fmt.Sprintf(`{"file":%q,"output":%q}`, fileName, out), false
}

// materializeSandboxFile downloads a tenant upload into a fresh temporary
// directory and returns the sandbox path, the on-disk file name, and a
// cleanup func. Only keys under the tenant's uploads prefix are accepted.
func (r *Runner) materializeSandboxFile(ctx context.Context, tenantID, rawURL string) (dir, fileName string, cleanup func(), err error) {
	parsed, parseErr := url.Parse(rawURL)
	if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", nil, errors.New("file must be an uploaded file URL from the conversation")
	}
	if !strings.Contains(parsed.Path, "tenants/"+tenantID+"/uploads/") {
		return "", "", nil, errors.New("file must belong to this workspace's uploads")
	}

	dir, err = os.MkdirTemp("", "argus-computer-")
	if err != nil {
		return "", "", nil, fmt.Errorf("prepare sandbox: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(dir) }

	ext := strings.ToLower(filepath.Ext(parsed.Path))
	switch ext {
	case ".csv", ".txt", ".tsv", ".log", ".md", ".json":
	case "":
		ext = ".csv"
	default:
		// Unknown extension: keep it, commands still treat it as text.
	}
	fileName = sandboxFileBase + ext

	fetchCtx, cancel := context.WithTimeout(ctx, computerFetchTimeout)
	defer cancel()
	req, reqErr := http.NewRequestWithContext(fetchCtx, http.MethodGet, rawURL, nil)
	if reqErr != nil {
		cleanup()
		return "", "", nil, reqErr
	}
	res, doErr := r.http.Do(req)
	if doErr != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("open the uploaded file: %w", doErr)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		cleanup()
		return "", "", nil, fmt.Errorf("open the uploaded file: status %s", res.Status)
	}
	target, createErr := os.Create(filepath.Join(dir, fileName))
	if createErr != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("prepare sandbox file: %w", createErr)
	}
	written, copyErr := io.Copy(target, io.LimitReader(res.Body, maxSandboxFileBytes+1))
	closeErr := target.Close()
	if copyErr != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("read the uploaded file: %w", copyErr)
	}
	if written > maxSandboxFileBytes {
		cleanup()
		return "", "", nil, fmt.Errorf("file is larger than %d MB; ask the owner for a smaller extract", maxSandboxFileBytes>>20)
	}
	if closeErr != nil {
		cleanup()
		return "", "", nil, closeErr
	}
	return dir, fileName, cleanup, nil
}

// runSandboxPipeline executes a validated read-only command pipeline (stages
// joined by |, like a shell pipeline but without a shell) inside dir.
func runSandboxPipeline(ctx context.Context, dir, command, fileName string) (string, error) {
	stages := splitPipeline(command)
	if len(stages) == 0 {
		return "", errors.New("empty command")
	}
	if len(stages) > 4 {
		return "", errors.New("at most 4 pipeline stages are allowed")
	}

	runCtx, cancel := context.WithTimeout(ctx, computerTimeout)
	defer cancel()

	argvs := make([][]string, len(stages))
	for i, stage := range stages {
		argv, err := validateStage(stage, fileName, i == 0)
		if err != nil {
			return "", err
		}
		argvs[i] = argv
	}

	var latestOut strings.Builder
	var stageCmds []*exec.Cmd
	type sandboxPipe struct{ read, write *os.File }
	var pipes []sandboxPipe
	defer func() {
		for _, p := range pipes {
			_ = p.read.Close()
			_ = p.write.Close()
		}
		for _, cmd := range stageCmds {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
	}()

	for i, argv := range argvs {
		cmd := exec.CommandContext(runCtx, argv[0], argv[1:]...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "LANG=C"}
		if i == 0 {
			cmd.Stdin = nil
		} else {
			cmd.Stdin = pipes[i-1].read
		}
		if i == len(argvs)-1 {
			cmd.Stdout = &latestOut
			cmd.Stderr = &latestOut
		} else {
			nextRead, nextWrite, pipeErr := os.Pipe()
			if pipeErr != nil {
				return "", pipeErr
			}
			pipes = append(pipes, sandboxPipe{read: nextRead, write: nextWrite})
			cmd.Stdout = nextWrite
		}
		stageCmds = append(stageCmds, cmd)
	}

	startErrs := make([]error, len(stageCmds))
	for i, cmd := range stageCmds {
		if err := cmd.Start(); err != nil {
			startErrs[i] = err
			break
		}
	}
	// Children own duplicated descriptors now; release the parent copies.
	for _, p := range pipes {
		_ = p.read.Close()
		_ = p.write.Close()
	}
	pipes = nil
	for i, err := range startErrs {
		if err != nil {
			return "", fmt.Errorf("cannot run %s: %w", filepath.Base(stageCmds[i].Path), err)
		}
	}
	// Wait so zombies are reaped; the last stage's output is what we keep.
	var waitErr error
	for i, cmd := range stageCmds {
		if err := cmd.Wait(); err != nil && i == len(stageCmds)-1 && runCtx.Err() == nil {
			waitErr = err
		}
	}
	if runCtx.Err() != nil {
		return "", errors.New("the command took too long and was stopped; use narrower filters or op=rows paging")
	}
	out := latestOut.String()
	if waitErr != nil && strings.TrimSpace(out) == "" {
		return "", fmt.Errorf("the command failed; check the command syntax and the file name %s", fileName)
	}
	if !utf8.ValidString(out) {
		out = strings.ToValidUTF8(out, string(utf8.RuneError))
	}
	return capComputerOutput(out), nil
}

// validateStage splits one pipeline stage into a validated argv. The first
// stage always ends up reading the sandbox file; later stages read stdin.
func validateStage(stage, fileName string, first bool) ([]string, error) {
	tokens := splitStageTokens(stage)
	if len(tokens) == 0 {
		return nil, errors.New("empty pipeline stage")
	}
	spec, allowed := computerBinaries[tokens[0]]
	if !allowed {
		allowedNames := make([]string, 0, len(computerBinaries))
		for name := range computerBinaries {
			allowedNames = append(allowedNames, name)
		}
		return nil, fmt.Errorf("%s is not available in the sandbox; allowed commands: %s", tokens[0], strings.Join(allowedNames, ", "))
	}

	safeOperand := func(token string) bool {
		return len(token) <= 200 && !strings.Contains(token, "/") && !strings.Contains(token, "..")
	}

	argv := []string{spec.path}
	expectValue := false
	patternUsed := false
	for _, token := range tokens[1:] {
		if expectValue {
			if !safeOperand(token) {
				return nil, fmt.Errorf("value %q is not allowed", token)
			}
			argv = append(argv, token)
			expectValue = false
			continue
		}
		if strings.HasPrefix(token, "-") && len(token) > 1 {
			if token == "--" {
				return nil, errors.New("the -- separator is not supported")
			}
			// Support concatenated short flags with values, e.g. -d, or -f2.
			if len(token) > 2 && spec.valueFlags[token[:2]] {
				value := token[2:]
				if !safeOperand(value) {
					return nil, fmt.Errorf("value %q is not allowed", value)
				}
				argv = append(argv, token[:2], value)
				continue
			}
			if !spec.flags[token] && !spec.valueFlags[token] {
				// Support combined boolean flags like grep -in or sort -ru.
				if expanded, ok := expandCombinedFlags(token, spec); ok {
					argv = append(argv, expanded...)
					continue
				}
				return nil, fmt.Errorf("flag %s is not allowed for %s in the sandbox", token, tokens[0])
			}
			argv = append(argv, token)
			if spec.valueFlags[token] {
				expectValue = true
			}
			continue
		}
		if token == fileName {
			argv = append(argv, token)
			continue
		}
		if spec.patternOK && !patternUsed && safeOperand(token) {
			patternUsed = true
			argv = append(argv, token)
			continue
		}
		if spec.operandSets && safeOperand(token) {
			argv = append(argv, token)
			continue
		}
		return nil, fmt.Errorf("only the sandbox file %s (and patterns) can be referenced in this step", fileName)
	}

	if first {
		refsFile := false
		for _, arg := range argv[1:] {
			if arg == fileName {
				refsFile = true
				break
			}
		}
		if !refsFile {
			argv = append(argv, fileName)
		}
	}
	return argv, nil
}

// expandCombinedFlags expands a token like -in into ["-i", "-n"] when every
// letter is an allowed single-char boolean flag for the binary. Combined
// value flags are refused as ambiguous.
func expandCombinedFlags(token string, spec computerBinarySpec) ([]string, bool) {
	if len(token) < 3 || token[0] != '-' {
		return nil, false
	}
	combined := token[1:]
	expanded := make([]string, 0, len(combined))
	for _, ch := range combined {
		flag := "-" + string(ch)
		if !spec.flags[flag] || spec.valueFlags[flag] {
			return nil, false
		}
		expanded = append(expanded, flag)
	}
	return expanded, true
}

// splitPipeline splits on | outside quotes.
func splitPipeline(command string) []string {
	var stages []string
	var current strings.Builder
	inSingle, inDouble := false, false
	for _, ch := range command {
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
			current.WriteRune(ch)
		case ch == '"' && !inSingle:
			inDouble = !inDouble
			current.WriteRune(ch)
		case ch == '|' && !inSingle && !inDouble:
			stages = append(stages, current.String())
			current.Reset()
		default:
			current.WriteRune(ch)
		}
	}
	stages = append(stages, current.String())
	out := make([]string, 0, len(stages))
	for _, stage := range stages {
		if trimmed := strings.TrimSpace(stage); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// splitStageTokens splits on whitespace outside quotes and strips quotes.
func splitStageTokens(stage string) []string {
	var tokens []string
	var current strings.Builder
	inSingle, inDouble := false, false
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, ch := range stage {
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case (ch == ' ' || ch == '\t') && !inSingle && !inDouble:
			flush()
		default:
			current.WriteRune(ch)
		}
	}
	flush()
	return tokens
}

func capComputerOutput(out string) string {
	if len(out) <= maxComputerOutput {
		return out
	}
	keep := utf8SafePrefix(out, maxComputerOutput)
	return keep + "\n[output cut; continue with narrower filters or op=rows paging]"
}

// csvStructuredRead performs quote-aware CSV reads: preview, rows, count.
func csvStructuredRead(dir, fileName string, args computerRequest) (string, bool) {
	op := strings.ToLower(strings.TrimSpace(args.Op))
	if op == "" {
		op = "preview"
	}
	switch op {
	case "preview", "rows", "count":
	default:
		return `{"error":"op must be preview, rows, or count"}`, false
	}
	delimiter := ","
	if args.Delim != "" {
		delimiter = args.Delim
		if utf8.RuneCountInString(delimiter) != 1 {
			return `{"error":"delimiter must be a single character"}`, false
		}
	}

	f, err := os.Open(filepath.Join(dir, fileName))
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error()), false
	}
	defer f.Close()

	reader := csv.NewReader(f)
	reader.Comma, _ = utf8.DecodeRuneInString(delimiter)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.ReuseRecord = false

	offset := args.Offset
	if offset < 0 {
		offset = 0
	}
	limit := args.Rows
	if limit <= 0 || limit > maxPreviewRows {
		if op == "preview" {
			limit = defaultPreviewRows
		} else {
			limit = 50
		}
	}

	var headers []string
	var rows [][]string
	total := 0
	skipped := 0
	dataIndex := 0
	for {
		record, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			// Skip malformed lines instead of failing the whole read.
			skipped++
			if skipped > 50 {
				break
			}
			continue
		}
		total++
		if dataIndex == 0 {
			// First well-formed record is treated as the header row.
			headers = record
			dataIndex++
			continue
		}
		if op == "count" {
			dataIndex++
			if dataIndex >= maxCSVScanRows {
				break
			}
			continue
		}
		if dataIndex <= offset {
			dataIndex++
			continue
		}
		if len(rows) < limit {
			row := make([]string, len(record))
			copy(row, record)
			rows = append(rows, row)
		}
		dataIndex++
		if dataIndex > maxCSVScanRows {
			break
		}
	}

	payload := map[string]any{"file": fileName, "total_rows_including_header": total}
	if skipped > 0 {
		payload["skipped_malformed_lines"] = skipped
	}
	switch op {
	case "count":
		payload["data_rows"] = maxInt(total-1, 0)
	case "preview", "rows":
		if len(headers) > 0 {
			payload["headers"] = headers
		}
		payload["returned_rows"] = len(rows)
		payload["offset"] = offset
		payload["rows"] = rows
		if dataIndex-1 > offset+len(rows) {
			payload["note"] = "more rows remain; call again with op=rows and a larger offset"
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return `{"error":"could not encode the file preview"}`, false
	}
	return string(encoded), false
}
