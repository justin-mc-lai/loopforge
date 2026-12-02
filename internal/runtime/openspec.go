// Package runtime owns process and CLI boundaries. This file is the only
// place that invokes the openspec CLI or parses its JSON/text output; callers
// receive strong types and never see raw CLI payloads.
package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"agentflow/internal/domain"
)

// OpenSpecBinary is the CLI invoked for binding inspections. It is a variable
// so deployments can point at a pinned binary without changing callers.
var OpenSpecBinary = "openspec"

var (
	// ErrChangeNotFound covers both a missing change and any show status
	// failure: such a change cannot be inspected or bound.
	ErrChangeNotFound = errors.New("openspec change not found")
	// ErrValidateFailed is returned with a *ValidateError carrying findings.
	ErrValidateFailed = errors.New("openspec change validation failed")
	// ErrInvalidChangeName rejects names that could escape the changes dir.
	ErrInvalidChangeName = errors.New("invalid openspec change name")
)

// OpenspecStatus is one entry in the CLI's status array. A non-empty array is
// a failure, even when the command exits 0.
type OpenspecStatus struct {
	Severity string `json:"severity,omitempty"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message,omitempty"`
}

// OpenspecScenario is one scenario parsed from a delta requirement.
type OpenspecScenario struct {
	Name    string `json:"name,omitempty"`
	RawText string `json:"rawText,omitempty"`
}

// OpenspecRequirement is one requirement carried by a delta.
type OpenspecRequirement struct {
	Name      string             `json:"name,omitempty"`
	Text      string             `json:"text,omitempty"`
	Scenarios []OpenspecScenario `json:"scenarios,omitempty"`
}

// OpenspecDelta is one parsed requirement delta from `openspec show --json`.
type OpenspecDelta struct {
	Spec         string                `json:"spec,omitempty"`
	Operation    string                `json:"operation,omitempty"`
	Description  string                `json:"description,omitempty"`
	Requirement  OpenspecRequirement   `json:"requirement,omitempty"`
	Requirements []OpenspecRequirement `json:"requirements,omitempty"`
}

// OpenspecDeltas is the strong-typed delta list carried by a show result.
type OpenspecDeltas []OpenspecDelta

// OpenspecRoot is the OpenSpec root reported by the show command.
type OpenspecRoot struct {
	Path   string `json:"path,omitempty"`
	Source string `json:"source,omitempty"`
}

// OpenspecShow is the successful shape of `openspec show <name> --json`.
type OpenspecShow struct {
	ID         string           `json:"id,omitempty"`
	Title      string           `json:"title,omitempty"`
	DeltaCount int              `json:"deltaCount,omitempty"`
	Deltas     OpenspecDeltas   `json:"deltas,omitempty"`
	Root       OpenspecRoot     `json:"root,omitempty"`
	Status     []OpenspecStatus `json:"status,omitempty"`
}

// ValidateFinding is one finding from `openspec validate --strict`.
type ValidateFinding struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// ValidateResult is the strong-typed validation outcome.
type ValidateResult struct {
	Valid    bool              `json:"valid"`
	Findings []ValidateFinding `json:"findings,omitempty"`
	Output   string            `json:"output,omitempty"`
}

// ValidateError carries findings while still matching errors.Is(err,
// ErrValidateFailed).
type ValidateError struct {
	Findings []ValidateFinding
	Output   string
}

func (e *ValidateError) Error() string {
	if e == nil {
		return ErrValidateFailed.Error()
	}
	return fmt.Sprintf("%s: %d finding(s)", ErrValidateFailed, len(e.Findings))
}

func (e *ValidateError) Unwrap() error { return ErrValidateFailed }

// BindingSnapshot is everything the API needs after one inspection: parsed
// show data, parsed validation findings, and a hash of the change's files.
type BindingSnapshot struct {
	ChangeName string            `json:"changeName"`
	ChangePath string            `json:"changePath"`
	Show       OpenspecShow      `json:"show"`
	Validation ValidateResult    `json:"validation"`
	FileHashes map[string]string `json:"fileHashes,omitempty"`
	ChangeHash string            `json:"changeHash,omitempty"`
	BaseCommit string            `json:"baseCommit,omitempty"`
}

// ParseShow decodes a captured `openspec show --json` payload. A non-empty
// status array is a failure even if the CLI exited successfully.
func ParseShow(raw []byte) (OpenspecShow, error) {
	var show OpenspecShow
	if err := json.Unmarshal(raw, &show); err != nil {
		return OpenspecShow{}, fmt.Errorf("解析 openspec show 输出失败: %w", err)
	}
	if len(show.Status) > 0 {
		message := strings.TrimSpace(show.Status[0].Message)
		if message == "" {
			message = strings.TrimSpace(show.Status[0].Code)
		}
		return show, fmt.Errorf("%w: %s", ErrChangeNotFound, message)
	}
	if strings.TrimSpace(show.ID) == "" {
		return show, fmt.Errorf("%w: openspec show 未返回 change ID", ErrChangeNotFound)
	}
	return show, nil
}

// ParseValidate decodes captured `openspec validate --strict` output. A zero
// exit code is valid; a non-zero code turns ✗ lines into typed findings.
func ParseValidate(raw []byte, exitCode int) (ValidateResult, error) {
	result := ValidateResult{Valid: exitCode == 0, Output: strings.TrimSpace(string(raw))}
	if result.Valid {
		return result, nil
	}
	lines := strings.Split(result.Output, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "✗") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(line, "✗"))
		severity, message := "error", body
		if strings.HasPrefix(body, "[") {
			if end := strings.Index(body, "]"); end > 0 {
				severity = strings.ToLower(strings.TrimSpace(body[1:end]))
				message = strings.TrimSpace(body[end+1:])
			}
		}
		if message == "" {
			continue
		}
		result.Findings = append(result.Findings, ValidateFinding{Severity: severity, Message: message})
	}
	if len(result.Findings) == 0 {
		message := result.Output
		if len(lines) > 0 {
			message = strings.TrimSpace(lines[0])
		}
		if message == "" {
			message = "openspec validate 失败"
		}
		result.Findings = []ValidateFinding{{Severity: "error", Message: message}}
	}
	return result, &ValidateError{Findings: result.Findings, Output: result.Output}
}

// InspectChange runs show, validate and file hashing for one change. The
// returned snapshot is fully typed; no caller parses CLI output.
func InspectChange(ctx context.Context, workdir, name string) (BindingSnapshot, error) {
	workdir = strings.TrimSpace(workdir)
	name = strings.TrimSpace(name)
	if workdir == "" {
		return BindingSnapshot{}, errors.New("仓库本地路径为空，无法检查 OpenSpec change")
	}
	if !validChangeName(name) {
		return BindingSnapshot{}, fmt.Errorf("%w: %q", ErrInvalidChangeName, name)
	}
	showRaw, showStderr, showCode, err := runCLI(ctx, workdir, OpenSpecBinary, "show", name, "--json")
	if err != nil {
		return BindingSnapshot{}, err
	}
	if showCode != 0 {
		detail := openspecFirstNonEmpty(string(showStderr), string(showRaw))
		if detail == "" {
			detail = "openspec show 退出码 " + fmt.Sprint(showCode)
		}
		return BindingSnapshot{}, fmt.Errorf("%w: %s", ErrChangeNotFound, detail)
	}
	show, err := ParseShow(showRaw)
	if err != nil {
		return BindingSnapshot{}, err
	}
	dir := ChangeDir(workdir, name)
	hashes, err := HashChangeFiles(dir)
	if err != nil {
		return BindingSnapshot{}, fmt.Errorf("%w: %v", ErrChangeNotFound, err)
	}
	snapshot := BindingSnapshot{
		ChangeName: name,
		ChangePath: dir,
		Show:       show,
		FileHashes: hashes,
		ChangeHash: domain.CanonicalChangeHash(hashes),
		BaseCommit: CurrentCommit(ctx, workdir),
	}
	validateRaw, _, exitCode, err := runCLI(ctx, workdir, OpenSpecBinary, "validate", name, "--strict")
	if err != nil {
		return snapshot, err
	}
	validation, validateErr := ParseValidate(validateRaw, exitCode)
	snapshot.Validation = validation
	if validateErr != nil {
		return snapshot, validateErr
	}
	return snapshot, nil
}

// ChangeDir resolves the on-disk change directory. The name is checked by
// validChangeName before this is used with untrusted input.
func ChangeDir(workdir, name string) string {
	return filepath.Join(workdir, "openspec", "changes", name)
}

func validChangeName(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.ContainsAny(name, `/\\`) && filepath.Base(name) == name
}

// HashChangeFiles hashes every regular file under dir, including hidden files
// such as .openspec.yaml. Keys are slash-separated relative paths.
func HashChangeFiles(dir string) (map[string]string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	hashes := map[string]string{}
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		hashes[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		return nil, err
	}
	return hashes, nil
}

// ChangeHash hashes a change directory without invoking the CLI; the dispatch
// guard uses it to detect edits after confirmation.
func ChangeHash(dir string) (string, error) {
	hashes, err := HashChangeFiles(dir)
	if err != nil {
		return "", err
	}
	return domain.CanonicalChangeHash(hashes), nil
}

// CurrentCommit records the repository baseline when a binding is inspected.
// A missing or non-git directory is not an error: the field is informational.
func CurrentCommit(ctx context.Context, workdir string) string {
	out, _, code, err := runCLI(ctx, workdir, "git", "rev-parse", "HEAD")
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// runCLI captures both streams and returns the exit code. A non-zero exit is
// not itself a Go error: validate uses it to signal findings in stdout.
func runCLI(ctx context.Context, workdir, binary string, args ...string) (stdout, stderr []byte, exitCode int, err error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = workdir
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &outBuf, &errBuf
	err = cmd.Run()
	if err == nil {
		return outBuf.Bytes(), errBuf.Bytes(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return outBuf.Bytes(), errBuf.Bytes(), exitErr.ExitCode(), nil
	}
	return outBuf.Bytes(), errBuf.Bytes(), -1, fmt.Errorf("%s %s 执行失败: %w", binary, strings.Join(args, " "), err)
}

func openspecFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
