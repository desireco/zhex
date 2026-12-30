package lang

import (
	_ "embed"
	"sort"
	"strings"
	"zhex/internal/zhexrt"
)

// Code is a diagnostic's stable identity: kebab-case, never renamed or
// reused, one anchored section per code in catalog.md.
type Code string

// Every diagnostic raised by this package carries one of these codes. Keep
// this list, the constructors' usage, and catalog.md in sync — the test in
// codes_test.go fails when they drift.
const (
	CodeDateParse             Code = "date-parse"
	CodeTimeParse             Code = "time-parse"
	CodeDurationParse         Code = "duration-parse"
	CodeTemporalInvalid       Code = "temporal-invalid"
	CodeTemporalRange         Code = "temporal-range"
	CodeInstantParse          Code = "instant-parse"
	CodeTimezoneLoad          Code = "timezone-load"
	CodeJSONSyntax            Code = "json-syntax"
	CodeJSONType              Code = "json-type"
	CodeJSONField             Code = "json-field"
	CodeJSONRange             Code = "json-range"
	CodeJSONDepth             Code = "json-depth"
	CodeXMLSyntax             Code = "xml-syntax"
	CodeXMLType               Code = "xml-type"
	CodeXMLField              Code = "xml-field"
	CodeXMLRange              Code = "xml-range"
	CodeXMLDepth              Code = "xml-depth"
	CodeArrayRange            Code = "array-range"
	CodeArrayRank             Code = "array-rank"
	CodeArrayShape            Code = "array-shape"
	CodeListRange             Code = "list-range"
	CodeTextRange             Code = "text-range"
	CodeCollectionLimit       Code = "collection-limit"
	CodeCollectionIterating   Code = "collection-iterating"
	CodeExitStatus            Code = "console-exit-status"
	CodeSourceUTF8            Code = "source-utf8"
	CodeTabCharacter          Code = "tab-character"
	CodeIndentation           Code = "indentation"
	CodeUnterminatedString    Code = "unterminated-string"
	CodeUnterminatedTextBlock Code = "unterminated-text-block"
	CodeTextBlock             Code = "text-block"
	CodeTextValue             Code = "text-value"
	CodeUnclosedDelimiter     Code = "unclosed-delimiter"
	CodeStringEscape          Code = "string-escape"
	CodeUnexpectedCharacter   Code = "unexpected-character"

	CodeExpectedToken       Code = "expected-token"
	CodeExpectedName        Code = "expected-name"
	CodeUnknownType         Code = "unknown-type"
	CodeInlineRecordArity   Code = "inline-record-arity"
	CodeExpectedIndent      Code = "expected-indent"
	CodeEmptyBlock          Code = "empty-block"
	CodeNestingLimit        Code = "nesting-limit"
	CodeLoopControl         Code = "loop-control"
	CodeDeferLocation       Code = "defer-location"
	CodeDeferResult         Code = "defer-result"
	CodeIntegerLiteralRange Code = "integer-literal-range"
	CodeIntegerLiteral      Code = "integer-literal"
	CodeExpectedExpression  Code = "expected-expression"
	CodeFlowStep            Code = "flow-step"
	CodeFlowLocation        Code = "flow-location"
	CodeIfLocation          Code = "if-location"
	CodeWithLocation        Code = "with-location"
	CodeWithSeed            Code = "with-seed"
	CodeWithStep            Code = "with-step"

	CodeUnknownName     Code = "unknown-name"
	CodeDuplicateName   Code = "duplicate-name"
	CodeDuplicateWord   Code = "duplicate-word"
	CodeWordResult      Code = "word-result"
	CodeUnusedValue     Code = "unused-value"
	CodeUnreadName      Code = "unread-name"
	CodeImmutableName   Code = "immutable-name"
	CodeAssignmentType  Code = "assignment-type"
	CodeConditionType   Code = "condition-type"
	CodeBranchType      Code = "branch-type"
	CodeRangeType       Code = "range-type"
	CodeRangeStep       Code = "range-step"
	CodeTryInput        Code = "try-input"
	CodeUnhandledResult Code = "unhandled-result"
	CodeUnaryType       Code = "unary-type"
	CodeOperandTypes    Code = "operand-types"
	CodeBoolOperand     Code = "bool-operand"
	CodeCompareType     Code = "compare-type"
	CodeOrderingType    Code = "ordering-type"
	CodeAdditionType    Code = "addition-type"
	CodeArithmeticType  Code = "arithmetic-type"
	CodeArgumentCount   Code = "argument-count"
	CodeArgumentType    Code = "argument-type"
	CodeUnknownWord     Code = "unknown-word"
	CodePrintType       Code = "print-type"
	CodeRangeContext    Code = "range-context"
	CodeMainParameters  Code = "main-parameters"

	CodeUseMissing  Code = "use-missing"
	CodeUseCycle    Code = "use-cycle"
	CodeUseReserved Code = "use-reserved"
	CodeUseLocation Code = "use-location"
	CodeModuleBody  Code = "module-body"

	CodeNeedsLimit      Code = "needs-limit"
	CodeNeedsService    Code = "needs-service"
	CodeNeedsLocation   Code = "needs-location"
	CodeUnneededService Code = "unneeded-service"

	CodePrivateUse Code = "private-use"

	CodeConstLocation Code = "const-location"
	CodeConstCycle    Code = "const-cycle"
	CodeConstExpr     Code = "const-expr"
	CodeConstType     Code = "const-type"

	CodeIntegerOverflow Code = "integer-overflow"
	CodeDivisionZero    Code = "division-zero"
	CodeIntShiftCount   Code = "int-shift-count"
	CodeIntShiftWidth   Code = "int-shift-width"
	CodeDepthLimit      Code = "depth-limit"
	CodeUnsupportedCode Code = "unsupported-code"
	CodeConsoleOutput   Code = "console-output"
	CodeConsoleInput    Code = "console-input"
	CodeTerminalRaw     Code = "terminal-raw"
	CodeTerminalSize    Code = "terminal-size"
	CodeNetRequest      Code = "net-request"
	CodeNetRead         Code = "net-read"
	CodeProcessRun      Code = "process-run"
	CodeProcessOpenURL  Code = "process-open-url"
	CodeProcessSpawn    Code = "process-spawn"
	CodeProcessIO       Code = "process-io"
	CodeCancelled       Code = "cancelled"
	CodeConsoleUTF8     Code = "console-utf8"
	CodeTextToInt       Code = "text-to-int"
	CodeReplaceEmpty    Code = "replace-empty"
	CodeTextOnce        Code = "text-once"
	CodeTextCodePoint   Code = "text-code-point"
	CodeTextPadWidth    Code = "text-pad-width"
	CodeTextPadFill     Code = "text-pad-fill"
	CodeTextRepeatCount Code = "text-repeat-count"
	CodeBufferRange     Code = "buffer-range"
	CodeBytesLimit      Code = "bytes-limit"
	CodeBytesRange      Code = "bytes-range"
	CodeBytesUTF8       Code = "bytes-utf8"
	CodeBufferUTF8      Code = "buffer-utf8"
	CodeEncodingDecode  Code = "encoding-decode"
	CodeRandomError     Code = "random-error"
	CodeFileOpen        Code = "file-open"
	CodeFileRead        Code = "file-read"
	CodeFileWrite       Code = "file-write"
	CodeFileUTF8        Code = "file-utf8"
	CodeFileLock        Code = "file-lock"
	CodeFileMode        Code = "file-mode"
	CodeFileExists      Code = "file-exists"
	CodeFileList        Code = "file-list"
	CodeFileSize        Code = "file-size"
	CodeFileModified    Code = "file-modified"
	CodeFileFreeSpace   Code = "file-free-space"
	CodeFileMakeFolder  Code = "file-make-folder"
	CodeFileDelete      Code = "file-delete"
	CodeFileMove        Code = "file-move"
	CodeFileSync        Code = "file-sync"
	CodeEnvRead         Code = "env-read"
	CodeNetListen       Code = "net-listen"
	CodeNetAccept       Code = "net-accept"
	CodeNetRespond      Code = "net-respond"
	CodeEnvParse        Code = "env-parse"
	CodeArgumentMissing Code = "argument-missing"
	CodeOptionInvalid   Code = "option-invalid"

	CodeDoctestMismatch Code = "doctest-mismatch"
	CodeDoctestCheck    Code = "doctest-check"
	CodeTestFailed      Code = "test-failed"
	CodeCheckEqual      Code = "check-equal"
	CodeCheckNotEqual   Code = "check-not-equal"
	CodeCheckTrue       Code = "check-true"
	CodeCheckFalse      Code = "check-false"
	CodeCheckFail       Code = "check-fail"
	CodeCheckClock      Code = "check-clock"
	CodeCheckFiles      Code = "check-files"

	CodeNotAvailableInBuild Code = "not-available-in-build"

	CodeSourceUnreadable Code = "source-unreadable"
	CodeOutputUnwritable Code = "output-unwritable"
)

var diagnosticCodes = []Code{
	CodeDateParse, CodeTimeParse, CodeDurationParse, CodeTemporalInvalid, CodeTemporalRange, CodeInstantParse, CodeTimezoneLoad,
	CodeExitStatus, CodeJSONSyntax, CodeJSONType, CodeJSONField, CodeJSONRange, CodeJSONDepth, CodeXMLSyntax, CodeXMLType, CodeXMLField, CodeXMLRange, CodeXMLDepth, CodeArrayRange, CodeArrayRank, CodeArrayShape, CodeListRange, CodeTextRange, CodeCollectionLimit, CodeCollectionIterating,
	CodeSourceUTF8, CodeTabCharacter, CodeIndentation, CodeUnterminatedString, CodeUnterminatedTextBlock, CodeTextBlock, CodeTextValue, CodeUnclosedDelimiter, CodeStringEscape, CodeUnexpectedCharacter,
	CodeExpectedToken, CodeExpectedName, CodeUnknownType, CodeInlineRecordArity, CodeExpectedIndent, CodeEmptyBlock, CodeNestingLimit,
	CodeLoopControl, CodeDeferLocation, CodeDeferResult, CodeIntegerLiteralRange, CodeIntegerLiteral, CodeExpectedExpression, CodeFlowStep, CodeFlowLocation, CodeIfLocation,
	CodeWithLocation, CodeWithSeed, CodeWithStep,
	CodeUnknownName, CodeDuplicateName, CodeDuplicateWord, CodeWordResult, CodeUnusedValue, CodeUnreadName, CodeImmutableName, CodeAssignmentType,
	CodeConditionType, CodeBranchType, CodeRangeType, CodeRangeStep, CodeTryInput, CodeUnhandledResult, CodeUnaryType, CodeOperandTypes, CodeBoolOperand,
	CodeCompareType, CodeOrderingType, CodeAdditionType, CodeArithmeticType, CodeArgumentCount, CodeArgumentType,
	CodeUnknownWord, CodePrintType, CodeRangeContext, CodeMainParameters,
	CodeUseMissing, CodeUseCycle, CodeUseReserved, CodeUseLocation, CodeModuleBody, CodePrivateUse,
	CodeNeedsLimit, CodeNeedsService, CodeNeedsLocation, CodeUnneededService,
	CodeConstLocation, CodeConstCycle, CodeConstExpr, CodeConstType,
	CodeIntegerOverflow, CodeDivisionZero, CodeIntShiftCount, CodeIntShiftWidth, CodeDepthLimit, CodeUnsupportedCode,
	CodeFileOpen, CodeFileRead, CodeFileWrite, CodeFileUTF8, CodeFileExists, CodeFileList, CodeFileSize, CodeFileModified, CodeFileFreeSpace, CodeFileLock, CodeFileMakeFolder, CodeFileMode, CodeFileDelete, CodeFileMove, CodeFileSync, CodeEnvRead, CodeEnvParse, CodeArgumentMissing, CodeOptionInvalid, CodeNetListen, CodeNetAccept, CodeNetRespond,
	CodeConsoleOutput, CodeConsoleInput, CodeTerminalRaw, CodeTerminalSize, CodeProcessRun, CodeProcessOpenURL, CodeProcessSpawn, CodeProcessIO, CodeNetRequest, CodeNetRead, CodeCancelled, CodeConsoleUTF8, CodeTextToInt, CodeReplaceEmpty, CodeTextOnce, CodeTextCodePoint, CodeTextPadWidth, CodeTextPadFill, CodeTextRepeatCount, CodeBufferRange, CodeBytesLimit, CodeBytesRange, CodeBytesUTF8, CodeBufferUTF8, CodeEncodingDecode, CodeRandomError,
	CodeDoctestMismatch, CodeDoctestCheck, CodeTestFailed,
	CodeCheckEqual, CodeCheckNotEqual, CodeCheckTrue, CodeCheckFalse, CodeCheckFail, CodeCheckClock, CodeCheckFiles,
	CodeNotAvailableInBuild, CodeSourceUnreadable, CodeOutputUnwritable,
}

//go:embed catalog.md
var catalogMarkdown string

// catalogCodes distinguishes built-in codes from application error.new
// codes: only the former carry a learn URL.
var catalogCodes = func() map[Code]bool {
	set := make(map[Code]bool, len(diagnosticCodes))
	for _, code := range diagnosticCodes {
		set[code] = true
	}
	return set
}()

// DocsURL returns the errors-page anchor for the code — the catalog's
// section the learn line and the JSON report's url field point at — or ""
// for codes outside the catalog, which own their own namespaces.
func (c Code) DocsURL() string {
	if !catalogCodes[c] {
		return ""
	}
	return zhexrt.LearnURL(string(c))
}

// DiagnosticCodes lists every code the language can raise, sorted.
func DiagnosticCodes() []string {
	codes := make([]string, len(diagnosticCodes))
	for i, code := range diagnosticCodes {
		codes[i] = string(code)
	}
	sort.Strings(codes)
	return codes
}

// CatalogMarkdown returns the full catalog: one "## code" section per code.
func CatalogMarkdown() string { return catalogMarkdown }

// CatalogEntry is one cataloged code with its catalog prose — the same
// entry the site's errors page renders from CatalogMarkdown.
type CatalogEntry struct {
	Code, Text string
}

// CatalogEntries splits the embedded catalog into one entry per
// "## code" section, in sorted DiagnosticCodes order: the data source
// for `zhex errors`, so the shipped guide cannot drift from the codes
// the tool raises.
func CatalogEntries() []CatalogEntry {
	var entries []CatalogEntry
	for i, section := range strings.Split(strings.TrimSpace(catalogMarkdown), "\n## ") {
		if i == 0 {
			continue // the intro before the first section
		}
		code, text, _ := strings.Cut(section, "\n")
		entries = append(entries, CatalogEntry{strings.TrimSpace(code), strings.TrimSpace(text)})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Code < entries[j].Code })
	return entries
}

// CodeHint returns the did-you-mean line for an unknown diagnostic code
// over the catalog's code names — the same closest-name machinery name
// and word hints use.
func CodeHint(code string) string { return suggestHint(code, DiagnosticCodes()) }
