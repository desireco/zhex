package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

func TestLeanLaws(t *testing.T) {
	if os.Getenv("ZHEX_TEST_LAWS") != "1" {
		t.Skip("opt in with just laws")
	}
	t.Setenv("TMPDIR", t.TempDir())
	library, err := filepath.Abs("../../laws")
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	guide := readLawFixture(t, "../../site/src/content/docs/laws.md")
	for _, name := range []string{"abs-law.zhex", "count-law.zhex", "counts.zhex", "literal-law.zhex", "record-law.zhex", "record-limits.zhex", "record-option-law.zhex", "shift-law.zhex", "AbsProof.lean", "CountProof.lean", "LiteralProof.lean", "RecordProof.lean", "RecordOptionProof.lean"} {
		fixture := readLawFixture(t, filepath.Join(library, "examples", name))
		if strings.HasSuffix(name, ".zhex") && !strings.Contains(guide, "```zhex\n"+fixture+"```") {
			t.Fatalf("website guide does not show the checked %s example", name)
		}
		writeLawFixture(t, project, name, fixture)
	}
	math := readLawFixture(t, "../../examples/modules/math.zhex")
	writeLawFixture(t, project, "math.zhex", math)

	absArgs := []string{"-library", library, "-word", "math.abs", "-requires", "abs-requires", "-expects", "abs-expects"}
	countArgs := []string{"-library", library, "-word", "counts.clamp-count", "-requires", "clamp-requires", "-expects", "clamp-expects"}
	invoke := func(t *testing.T, args []string, law, proof string) (string, string, error) {
		t.Helper()
		var output, log bytes.Buffer
		options := append(append([]string(nil), args...), "-proof", filepath.Join(project, proof), filepath.Join(project, law))
		err := run(options, &output, &log)
		return output.String(), log.String(), err
	}
	var absArtifacts string
	t.Run("absolute value", func(sub *testing.T) {
		output, log, err := invoke(sub, append([]string{"-keep-artifacts"}, absArgs...), "abs-law.zhex", "AbsProof.lean")
		if err != nil || !strings.Contains(output, "Verified math.abs") || !strings.Contains(log, "Proof axioms:") {
			sub.Fatalf("%v\n%s\n%s", err, log, output)
		}
		line, _, _ := strings.Cut(log, "\n")
		absArtifacts, _ = strings.CutPrefix(line, "Lean artifacts: ")
		t.Cleanup(func() { _ = os.RemoveAll(absArtifacts) })
	})
	t.Run("separate project", func(t *testing.T) {
		output, log, err := invoke(t, countArgs, "count-law.zhex", "CountProof.lean")
		if err != nil || !strings.Contains(output, "Verified counts.clamp-count") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
	})
	for _, tc := range []struct{ name, source, word, requires, expects, proof string }{
		{"integer literal spellings", "literal-law.zhex", "literal", "literal-requires", "literal-expects", "LiteralProof.lean"},
		{"nominal record", "record-law.zhex", "record-limits.normalize", "normalize-requires", "normalize-expects", "RecordProof.lean"},
		{"scalar option", "record-option-law.zhex", "nonnegative", "option-requires", "option-expects", "RecordOptionProof.lean"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"-library", library, "-word", tc.word, "-requires", tc.requires, "-expects", tc.expects}
			output, log, err := invoke(t, args, tc.source, tc.proof)
			if err != nil || !strings.Contains(output, "Verified "+tc.word) || !strings.Contains(log, "Proof axioms:") {
				t.Fatalf("%v\n%s\n%s", err, log, output)
			}
		})
	}
	t.Run("wave b pure zhex", func(t *testing.T) {
		waveBSrc := `type Pair = record
    x: Int
    flag: Bool

type Op = choice
    Zero
    Bump(delta: Int)

type Task = record
    pair: Pair
    op: Op

word add-step(n: Int, step: Int = 1) -> Int
    n + step

word eval-task(task: Task) -> Int
    let base = match task.op
        case Op.Zero
            0
        case Op.Bump(d)
            if task.pair.flag
                task.pair.x + d
            else
                task.pair.x
    base |> add-step

word task-requires(task: Task) -> Bool
    match task.op
        case Op.Zero
            true
        case Op.Bump(d)
            task.pair.x >= -1000 and task.pair.x <= 1000 and d >= -1000 and d <= 1000

word task-expects(task: Task, answer: Int) -> Bool
    match task.op
        case Op.Zero
            answer == 1
        case Op.Bump(d)
            if task.pair.flag
                answer == task.pair.x + d + 1
            else
                answer == task.pair.x + 1
`
		waveBProof := `import LawModel

namespace ZhexLawProof

private theorem inRange_small (x : Int) (hlo : -2001 ≤ x) (hhi : x ≤ 2001) : Laws.inRange x := by
  unfold Laws.inRange Laws.minInt Laws.maxInt
  omega

theorem proof : ZhexLaw.Goal := by
  intro task hRange
  rcases task with ⟨⟨x, flag⟩, op⟩
  cases op with
  | «variant:Zero» =>
    refine ⟨true, ?_, ?_⟩
    · simp [ZhexLaw.«word:task-requires», Laws.enter, Laws.bind]
    · intro _
      refine ⟨1, ?_, ?_⟩
      · simp [ZhexLaw.«word:eval-task», ZhexLaw.«word:add-step», Laws.enter, Laws.bind, Laws.add, Laws.inRange, Laws.minInt, Laws.maxInt]
      · simp [ZhexLaw.«word:task-expects», Laws.enter, Laws.bind]
  | «variant:Bump» d =>
    by_cases hOk : (-1000 ≤ x ∧ x ≤ 1000 ∧ -1000 ≤ d ∧ d ≤ 1000)
    · rcases hOk with ⟨hx1, hx2, hd1, hd2⟩
      refine ⟨true, ?_, ?_⟩
      · simp [ZhexLaw.«word:task-requires», Laws.enter, Laws.bind, hx1, hx2, hd1, hd2]
      · intro _
        cases flag with
        | false =>
          have hr1 : Laws.inRange (x + 1) := inRange_small (x + 1) (by omega) (by omega)
          refine ⟨x + 1, ?_, ?_⟩
          · simp [ZhexLaw.«word:eval-task», ZhexLaw.«word:add-step», Laws.enter, Laws.bind, Laws.add, hr1]
          · simp [ZhexLaw.«word:task-expects», Laws.enter, Laws.bind, Laws.add, hr1]
        | true =>
          have hr1 : Laws.inRange (x + d) := inRange_small (x + d) (by omega) (by omega)
          have hr2 : Laws.inRange (x + d + 1) := inRange_small (x + d + 1) (by omega) (by omega)
          refine ⟨x + d + 1, ?_, ?_⟩
          · simp [ZhexLaw.«word:eval-task», ZhexLaw.«word:add-step», Laws.enter, Laws.bind, Laws.add, hr1, hr2]
          · simp [ZhexLaw.«word:task-expects», Laws.enter, Laws.bind, Laws.add, hr1, hr2]
    · refine ⟨false, ?_, by intro h; cases h⟩
      by_cases h1 : -1000 ≤ x
      · by_cases h2 : x ≤ 1000
        · by_cases h3 : -1000 ≤ d
          · have h4 : ¬(d ≤ 1000) := by omega
            simp [ZhexLaw.«word:task-requires», Laws.enter, Laws.bind, h1, h2, h3, h4]
          · simp [ZhexLaw.«word:task-requires», Laws.enter, Laws.bind, h1, h2, h3]
        · simp [ZhexLaw.«word:task-requires», Laws.enter, Laws.bind, h1, h2]
      · simp [ZhexLaw.«word:task-requires», Laws.enter, Laws.bind, h1]

end ZhexLawProof
`
		writeLawFixture(t, project, "waveb-law.zhex", waveBSrc)
		writeLawFixture(t, project, "WaveBProof.lean", waveBProof)
		args := []string{"-library", library, "-word", "eval-task", "-requires", "task-requires", "-expects", "task-expects"}
		output, log, err := invoke(t, args, "waveb-law.zhex", "WaveBProof.lean")
		if err != nil || !strings.Contains(output, "Verified eval-task") || !strings.Contains(log, "Proof axioms:") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
	})
	t.Run("wave c bounded recursion", func(t *testing.T) {
		waveCSrc := `word countdown(n: Int) -> Int
    if n <= 0
        0
    else
        countdown(n - 1)

word countdown-requires(n: Int) -> Bool
    n >= 0 and n <= 255

word countdown-expects(n: Int, answer: Int) -> Bool
    answer == 0
`
		waveCProof := `import LawModel

namespace ZhexLawProof

private theorem countdown_fuel_ok :
    ∀ (k : Nat) (fuel : Nat), k < fuel → k ≤ 255 →
      ZhexLaw.«word:countdown#fuel» fuel (k : Int) = Except.ok 0 := by
  intro k
  induction k with
  | zero =>
    intro fuel hlt _
    cases fuel with
    | zero => omega
    | succ f =>
      simp [ZhexLaw.«word:countdown#fuel», Laws.bind]
  | succ k ih =>
    intro fuel hlt hle
    cases fuel with
    | zero => omega
    | succ f =>
      have hr : Laws.inRange ((k : Int) + 1 - 1) := by
        unfold Laws.inRange Laws.minInt Laws.maxInt
        omega
      have hsub : Laws.sub ((k : Int) + 1) 1 = Except.ok (k : Int) := by
        unfold Laws.sub
        dsimp only
        rw [if_pos hr]
        congr 1
        omega
      simp [ZhexLaw.«word:countdown#fuel», Laws.bind, hsub]
      exact ih f (by omega) (by omega)

theorem proof : ZhexLaw.Goal := by
  intro n hRange
  by_cases hOk : (0 ≤ n ∧ n ≤ 255)
  · rcases hOk with ⟨hlo, hhi⟩
    refine ⟨true, ?_, ?_⟩
    · simp [ZhexLaw.«word:countdown-requires», Laws.enter, Laws.bind, hlo, hhi]
    · intro _
      refine ⟨0, ?_, ?_⟩
      · have hEq : ((n.toNat : Nat) : Int) = n := by omega
        have hFuel := countdown_fuel_ok n.toNat 256 (by omega) (by omega)
        rw [hEq] at hFuel
        simpa [ZhexLaw.«word:countdown»] using hFuel
      · simp [ZhexLaw.«word:countdown-expects», Laws.enter, Laws.bind]
  · refine ⟨false, ?_, by intro h; cases h⟩
    by_cases h1 : 0 ≤ n
    · have h2 : ¬(n ≤ 255) := by omega
      simp [ZhexLaw.«word:countdown-requires», Laws.enter, Laws.bind, h1, h2]
    · simp [ZhexLaw.«word:countdown-requires», Laws.enter, Laws.bind, h1]

end ZhexLawProof
`
		writeLawFixture(t, project, "wavec-law.zhex", waveCSrc)
		writeLawFixture(t, project, "WaveCProof.lean", waveCProof)
		args := []string{"-library", library, "-word", "countdown", "-requires", "countdown-requires", "-expects", "countdown-expects", "-keep-artifacts"}
		output, log, err := invoke(t, args, "wavec-law.zhex", "WaveCProof.lean")
		if err != nil || !strings.Contains(output, "Verified countdown") || !strings.Contains(log, "Proof axioms:") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
		// Differential depth-limit check: countdown(255) = 0, countdown(256) = depth-limit.
		line, _, _ := strings.Cut(log, "\n")
		recWork, _ := strings.CutPrefix(line, "Lean artifacts: ")
		t.Cleanup(func() { _ = os.RemoveAll(recWork) })
		pin := strings.TrimSpace(readLawFixture(t, filepath.Join(library, "lean-toolchain")))
		leanCmd, err := pinnedLean(pin)
		if err != nil {
			t.Fatal(err)
		}
		leanCmd, err = workingLean(leanCmd, recWork, pin)
		if err != nil {
			t.Fatal(err)
		}
		probe := `import LawModel
open ZhexLaw

def showOutcome [ToString α] : Laws.Outcome α → String
  | .ok value => toString value
  | .error .integerOverflow => "integer-overflow"
  | .error .divisionByZero => "division-zero"
  | .error .invalidShiftCount => "int-shift-count"
  | .error .depthLimit => "depth-limit"
  | .error .indexRange => "list-range"
  | .error (.propagated e) => e.code

#eval IO.println (showOutcome («word:countdown» 0 255))
#eval IO.println (showOutcome («word:countdown» 0 256))
`
		writeLawFixture(t, recWork, "ProbeRec.lean", probe)
		var leanOut bytes.Buffer
		if err := runLean(leanCmd, recWork, &leanOut, "ProbeRec.lean"); err != nil {
			t.Fatalf("ProbeRec.lean failed: %v\n%s", err, leanOut.String())
		}
		if leanOut.String() != "0\ndepth-limit\n" {
			t.Fatalf("unexpected recursive depth probe output: %q", leanOut.String())
		}
		// Verify the real Zhex interpreter matches at 255 and 256.
		for _, tc := range []struct {
			n    string
			want string
		}{{"255", "0\n"}, {"256", "depth-limit"}} {
			var zout bytes.Buffer
			err := lang.Run("rec-check.zhex", waveCSrc+"\nprint(countdown("+tc.n+"))\n", strings.NewReader(""), &zout)
			if tc.want == "depth-limit" {
				if err == nil || !strings.Contains(err.Error(), "depth-limit") {
					t.Fatalf("countdown(%s) in Zhex: got %q, err=%v; want depth-limit", tc.n, zout.String(), err)
				}
			} else if err != nil || zout.String() != tc.want {
				t.Fatalf("countdown(%s) in Zhex: got %q, err=%v; want %q", tc.n, zout.String(), err, tc.want)
			}
		}
	})
	t.Run("wave d loops and var bindings", func(t *testing.T) {
		waveDSrc := `word sum-to(n: Int) -> Int
    var total = 0
    for i in range(0, n)
        total = total + i
    total

word sum-requires(n: Int) -> Bool
    n >= 0 and n <= 100

word sum-expects(n: Int, answer: Int) -> Bool
    answer >= 0 and 2 * answer == n * (n - 1)
`
		waveDProof := `import LawModel

namespace ZhexLawProof

private theorem inRange_small (x : Int) (hlo : -100000 ≤ x) (hhi : x ≤ 100000) : Laws.inRange x := by
  unfold Laws.inRange Laws.minInt Laws.maxInt
  omega

private theorem add_small (a b : Int) (hlo : -100000 ≤ a + b) (hhi : a + b ≤ 100000) :
    Laws.add a b = Except.ok (a + b) := by
  have hr : Laws.inRange (a + b) := inRange_small (a + b) hlo hhi
  unfold Laws.add
  dsimp only
  rw [if_pos hr]

private theorem sum_aux :
    ∀ (k : Nat) (cur acc : Int),
      0 ≤ cur → 0 ≤ acc → cur + (k : Int) ≤ 100 → acc + (k : Int) * 100 ≤ 10000 →
      ∃ out : Int,
        Laws.forRangeAux k cur acc (fun i total => Laws.bind (Except.ok total) (fun v1 => Laws.bind (Except.ok i) (fun v2 => Laws.bind (Laws.add v1 v2) (fun v3 => Except.ok v3)))) = Except.ok out ∧
        2 * out = 2 * acc + (k : Int) * (2 * cur + (k : Int) - 1) ∧
        0 ≤ out ∧ out ≤ 10000 := by
  intro k
  induction k with
  | zero =>
    intro cur acc _ hacc _ haccHi
    refine ⟨acc, ?_, ?_, ?_, ?_⟩
    · simp [Laws.forRangeAux]
    · omega
    · omega
    · omega
  | succ k ih =>
    intro cur acc hcur hacc hbound haccHi
    have hadd : Laws.add acc cur = Except.ok (acc + cur) := add_small acc cur (by omega) (by omega)
    have hstep := ih (cur + 1) (acc + cur) (by omega) (by omega) (by omega) (by omega)
    rcases hstep with ⟨out, hout, heq, hpos, hhi⟩
    refine ⟨out, ?_, ?_, hpos, hhi⟩
    · unfold Laws.forRangeAux
      dsimp only
      simp only [Laws.bind, hadd]
      exact hout
    · grind

theorem proof : ZhexLaw.Goal := by
  intro n hRange
  by_cases hOk : (0 ≤ n ∧ n ≤ 100)
  · rcases hOk with ⟨hlo, hhi⟩
    refine ⟨true, ?_, ?_⟩
    · simp [ZhexLaw.«word:sum-requires», Laws.enter, Laws.bind, hlo, hhi]
    · intro _
      by_cases hpos : 0 < n
      · have hToNat : ((n.toNat : Nat) : Int) = n := by omega
        have hres := sum_aux n.toNat 0 0 (by omega) (by omega) (by omega) (by omega)
        rcases hres with ⟨out, hout, heq, hge, houtHi⟩
        have hEq2 : 2 * out = n * (n - 1) := by grind
        have hr2out : Laws.inRange (2 * out) := inRange_small (2 * out) (by omega) (by omega)
        have hrNm1 : Laws.inRange (n - 1) := inRange_small (n - 1) (by omega) (by omega)
        have hrProd : Laws.inRange (n * (n - 1)) := inRange_small (n * (n - 1)) (by omega) (by omega)
        refine ⟨out, ?_, ?_⟩
        · simp only [ZhexLaw.«word:sum-to», Laws.enter, Laws.forRange, show (0 : Nat) < 256 by omega, ↓reduceIte, Laws.bind, show (0 : Int) < n by omega, show (n - 0).toNat = n.toNat by omega]
          simp only [Laws.bind] at hout
          rw [hout]
        · simp only [ZhexLaw.«word:sum-expects», Laws.enter, Laws.bind, Laws.mul, Laws.sub]
          simp [hge, hrNm1, hrProd, hEq2]
      · have hn0 : n = 0 := by omega
        subst hn0
        refine ⟨0, ?_, ?_⟩
        · simp [ZhexLaw.«word:sum-to», Laws.enter, Laws.bind, Laws.forRange]
        · simp [ZhexLaw.«word:sum-expects», Laws.enter, Laws.bind, Laws.mul, Laws.sub, Laws.inRange, Laws.minInt, Laws.maxInt]
  · refine ⟨false, ?_, by intro h; cases h⟩
    by_cases h1 : 0 ≤ n
    · have h2 : ¬(n ≤ 100) := by omega
      simp [ZhexLaw.«word:sum-requires», Laws.enter, Laws.bind, h1, h2]
    · simp [ZhexLaw.«word:sum-requires», Laws.enter, Laws.bind, h1]

end ZhexLawProof
`
		writeLawFixture(t, project, "waved-law.zhex", waveDSrc)
		writeLawFixture(t, project, "WaveDProof.lean", waveDProof)
		args := []string{"-library", library, "-word", "sum-to", "-requires", "sum-requires", "-expects", "sum-expects", "-keep-artifacts"}
		output, log, err := invoke(t, args, "waved-law.zhex", "WaveDProof.lean")
		if err != nil || !strings.Contains(output, "Verified sum-to") || !strings.Contains(log, "Proof axioms:") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
		// Differential check against the Go interpreter for negative, zero, and positive ranges.
		line, _, _ := strings.Cut(log, "\n")
		loopWork, _ := strings.CutPrefix(line, "Lean artifacts: ")
		t.Cleanup(func() { _ = os.RemoveAll(loopWork) })
		pin := strings.TrimSpace(readLawFixture(t, filepath.Join(library, "lean-toolchain")))
		leanCmd, err := pinnedLean(pin)
		if err != nil {
			t.Fatal(err)
		}
		leanCmd, err = workingLean(leanCmd, loopWork, pin)
		if err != nil {
			t.Fatal(err)
		}
		probe := `import LawModel
open ZhexLaw

def showOutcome [ToString α] : Laws.Outcome α → String
  | .ok value => toString value
  | .error .integerOverflow => "integer-overflow"
  | .error .divisionByZero => "division-zero"
  | .error .invalidShiftCount => "int-shift-count"
  | .error .depthLimit => "depth-limit"
  | .error .indexRange => "list-range"
  | .error (.propagated e) => e.code

#eval IO.println (showOutcome («word:sum-to» 0 (-5)))
#eval IO.println (showOutcome («word:sum-to» 0 0))
#eval IO.println (showOutcome («word:sum-to» 0 10))
`
		writeLawFixture(t, loopWork, "ProbeLoop.lean", probe)
		var leanOut bytes.Buffer
		if err := runLean(leanCmd, loopWork, &leanOut, "ProbeLoop.lean"); err != nil {
			t.Fatalf("ProbeLoop.lean failed: %v\n%s", err, leanOut.String())
		}
		var zout bytes.Buffer
		if err := lang.Run("loop-check.zhex", waveDSrc+"\nprint(sum-to(-5))\nprint(sum-to(0))\nprint(sum-to(10))\n", strings.NewReader(""), &zout); err != nil {
			t.Fatalf("Zhex loop check failed: %v", err)
		}
		if leanOut.String() != zout.String() || zout.String() != "0\n0\n45\n" {
			t.Fatalf("loop mismatch: Lean=%q Zhex=%q", leanOut.String(), zout.String())
		}
	})
	t.Run("wave e result try catch", func(t *testing.T) {
		waveESrc := `word positive-only(n: Int) -> Result<Int, Error>
    if n <= 0
        err(error.new("non-positive", "expected > 0"))
    else
        ok(n)

word bump-positive(n: Int) -> Int
    let x = positive-only(n) try
    x + 1

word bump-requires(n: Int) -> Bool
    n <= 1000

word bump-expects(n: Int, outcome: Option<Int>) -> Bool
    if n <= 0
        match outcome
            case Option.None
                true
            case Option.Some(_)
                false
    else
        match outcome
            case Option.None
                false
            case Option.Some(v)
                v == n + 1
`
		waveEProof := `import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  intro n hRange
  by_cases hhi : n ≤ 1000
  · refine ⟨true, ?_, ?_⟩
    · simp [ZhexLaw.«word:bump-requires», Laws.enter, Laws.bind, hhi]
    · intro _
      by_cases hle : n ≤ 0
      · refine ⟨Laws.Result.err (Laws.ZError.mk "non-positive" "expected > 0"), ?_, ?_⟩
        · simp [ZhexLaw.«word:bump-positive», ZhexLaw.«word:positive-only», Laws.enter, Laws.bind, Laws.tryResult, Laws.finishExplicitResult, Laws.finishInferredResult, hle]
        · simp [ZhexLaw.«word:bump-expects», Laws.enter, Laws.bind, Laws.Result.toOption, hle]
      · have hr : Laws.inRange (n + 1) := by
          unfold Laws.inRange Laws.minInt Laws.maxInt
          omega
        refine ⟨Laws.Result.ok (n + 1), ?_, ?_⟩
        · simp [ZhexLaw.«word:bump-positive», ZhexLaw.«word:positive-only», Laws.enter, Laws.bind, Laws.tryResult, Laws.finishExplicitResult, Laws.finishInferredResult, Laws.add, hle, hr]
        · simp [ZhexLaw.«word:bump-expects», Laws.enter, Laws.bind, Laws.Result.toOption, Laws.add, hle, hr]
  · refine ⟨false, ?_, by intro h; cases h⟩
    simp [ZhexLaw.«word:bump-requires», Laws.enter, Laws.bind, hhi]

end ZhexLawProof
`
		writeLawFixture(t, project, "wavee-law.zhex", waveESrc)
		writeLawFixture(t, project, "WaveEProof.lean", waveEProof)
		args := []string{"-library", library, "-word", "bump-positive", "-requires", "bump-requires", "-expects", "bump-expects"}
		output, log, err := invoke(t, args, "wavee-law.zhex", "WaveEProof.lean")
		if err != nil || !strings.Contains(output, "Verified bump-positive") || !strings.Contains(log, "Proof axioms:") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
	})
	t.Run("catch on an Option", func(t *testing.T) {
		source := `word or-zero(n: Option<Int>) -> Int
    n catch 0

word any-option(n: Option<Int>) -> Bool
    true

word is-value-or-zero(n: Option<Int>, out: Int) -> Bool
    match n
        case Option.None
            out == 0
        case Option.Some(v)
            out == v
`
		proof := `import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  intro n hRange
  refine ⟨true, ?_, ?_⟩
  · simp [ZhexLaw.«word:any-option», Laws.enter]
  · intro _
    cases n with
    | none =>
      refine ⟨0, ?_, ?_⟩
      · simp [ZhexLaw.«word:or-zero», Laws.enter, Laws.bind]
      · simp [ZhexLaw.«word:is-value-or-zero», Laws.enter, Laws.bind]
    | some v =>
      refine ⟨v, ?_, ?_⟩
      · simp [ZhexLaw.«word:or-zero», Laws.enter, Laws.bind]
      · simp [ZhexLaw.«word:is-value-or-zero», Laws.enter, Laws.bind]

end ZhexLawProof
`
		writeLawFixture(t, project, "option-catch.zhex", source)
		writeLawFixture(t, project, "OptionCatchProof.lean", proof)
		args := []string{"-library", library, "-word", "or-zero", "-requires", "any-option", "-expects", "is-value-or-zero"}
		output, log, err := invoke(t, args, "option-catch.zhex", "OptionCatchProof.lean")
		if err != nil || !strings.Contains(output, "Verified or-zero") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
	})
	t.Run("wave f string and list", func(t *testing.T) {
		waveFSrc := `word double-reverse(s: String) -> String
    text.reverse(text.reverse(s))

word rev-requires(s: String) -> Bool
    true

word rev-expects(s: String, out: String) -> Bool
    out == s and text.length(out) == text.length(s)
`
		waveFProof := `import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  intro s
  refine ⟨true, ?_, ?_⟩
  · simp [ZhexLaw.«word:rev-requires», Laws.enter]
  · intro _
    refine ⟨s, ?_, ?_⟩
    · simp [ZhexLaw.«word:double-reverse», Laws.enter, Laws.bind, Laws.textReverse]
    · simp [ZhexLaw.«word:rev-expects», Laws.enter, Laws.bind, Laws.textLength]

end ZhexLawProof
`
		writeLawFixture(t, project, "wavef-law.zhex", waveFSrc)
		writeLawFixture(t, project, "WaveFProof.lean", waveFProof)
		args := []string{"-library", library, "-word", "double-reverse", "-requires", "rev-requires", "-expects", "rev-expects", "-keep-artifacts"}
		output, log, err := invoke(t, args, "wavef-law.zhex", "WaveFProof.lean")
		if err != nil || !strings.Contains(output, "Verified double-reverse") || !strings.Contains(log, "Proof axioms:") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
		// Differential check of String and List operations against the Go interpreter.
		line, _, _ := strings.Cut(log, "\n")
		collWork, _ := strings.CutPrefix(line, "Lean artifacts: ")
		t.Cleanup(func() { _ = os.RemoveAll(collWork) })
		pin := strings.TrimSpace(readLawFixture(t, filepath.Join(library, "lean-toolchain")))
		leanCmd, err := pinnedLean(pin)
		if err != nil {
			t.Fatal(err)
		}
		leanCmd, err = workingLean(leanCmd, collWork, pin)
		if err != nil {
			t.Fatal(err)
		}
		probe := `import LawModel
open ZhexLaw

def showOutcome [ToString α] : Laws.Outcome α → String
  | .ok value => toString value
  | .error .integerOverflow => "integer-overflow"
  | .error .divisionByZero => "division-zero"
  | .error .invalidShiftCount => "int-shift-count"
  | .error .depthLimit => "depth-limit"
  | .error .indexRange => "list-range"
  | .error (.propagated e) => e.code

#eval IO.println (showOutcome (Laws.listGet ([10, 20, 30] : List Int) (-1)))
#eval IO.println (showOutcome (Laws.listGet ([10, 20, 30] : List Int) 5))
#eval IO.println (showOutcome (Laws.listFirst ([10, 20] : List Int)))
#eval IO.println (showOutcome (Laws.listLast ([10, 20] : List Int)))
#eval IO.println (showOutcome (Laws.listFirst ([] : List Int)))
#eval IO.println (showOutcome (Laws.listSlice ([1, 2, 3, 4] : List Int) 1 (-1)))
#eval IO.println (showOutcome (Laws.listContains ([1, 2, 3] : List Int) 2))
#eval IO.println (showOutcome (Laws.textReverse "zhex"))
#eval IO.println (showOutcome (Laws.textLength "zhex"))
#eval IO.println (showOutcome (Laws.textContains "zhex-laws" "laws"))
#eval IO.println (showOutcome (Laws.textStartsWith "zhex-laws" "zhex"))
#eval IO.println (showOutcome (Laws.textEndsWith "zhex-laws" "laws"))
#eval IO.println (showOutcome (Laws.textJoin ["a", "b", "c"] "-"))
#eval IO.println (showOutcome (Laws.intToString (-42)))
`
		writeLawFixture(t, collWork, "ProbeColl.lean", probe)
		var leanOut bytes.Buffer
		if err := runLean(leanCmd, collWork, &leanOut, "ProbeColl.lean"); err != nil {
			t.Fatalf("ProbeColl.lean failed: %v\n%s", err, leanOut.String())
		}
		want := strings.Join([]string{
			"30",
			"list-range",
			"10",
			"20",
			"list-range",
			"[2, 3]",
			"true",
			"xehz",
			"4",
			"true",
			"true",
			"true",
			"a-b-c",
			"-42",
		}, "\n") + "\n"
		if leanOut.String() != want {
			t.Fatalf("collection probe mismatch:\nLean:\n%s\nWant:\n%s", leanOut.String(), want)
		}
	})
	t.Run("changed implementation or precondition", func(t *testing.T) {
		writeLawFixture(t, project, "math.zhex", strings.Replace(math, "if n < 0 then 0 - n else n", "if n < 0 then 0 - n else 0", 1))
		output, log, err := invoke(t, absArgs, "abs-law.zhex", "AbsProof.lean")
		writeLawFixture(t, project, "math.zhex", math)
		if err == nil || output != "" || !strings.Contains(log, "Proof.lean:") {
			t.Fatalf("changed implementation: %v\n%s\n%s", err, log, output)
		}
		law := readLawFixture(t, filepath.Join(project, "abs-law.zhex"))
		writeLawFixture(t, project, "unrestricted.zhex", strings.Replace(law, "n != -170141183460469231731687303715884105728", "true", 1))
		output, log, err = invoke(t, absArgs, "unrestricted.zhex", "AbsProof.lean")
		if err == nil || output != "" || !strings.Contains(log, "Proof.lean:") {
			t.Fatalf("changed precondition: %v\n%s\n%s", err, log, output)
		}
	})
	t.Run("changed literal spelling", func(t *testing.T) {
		// The law pins the Int each spelling folds to: a spelling that folds
		// to another value, or a decimal expectation naming another value,
		// breaks the proof the way a changed implementation does.
		law := readLawFixture(t, filepath.Join(project, "literal-law.zhex"))
		literalArgs := []string{"-library", library, "-word", "literal", "-requires", "literal-requires", "-expects", "literal-expects"}
		for _, tc := range []struct{ name, changed string }{
			{"spelling", strings.Replace(law, "0o600", "0o601", 1)},
			{"expectation", strings.Replace(law, "answer == 255", "answer == 256", 1)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				writeLawFixture(t, project, "changed-literal.zhex", tc.changed)
				output, log, err := invoke(t, literalArgs, "changed-literal.zhex", "LiteralProof.lean")
				if err == nil || output != "" || !strings.Contains(log, "Proof.lean:") {
					t.Fatalf("changed %s: %v\n%s\n%s", tc.name, err, log, output)
				}
			})
		}
	})
	t.Run("invalid proofs", func(t *testing.T) {
		// countProof proves counts.clamp-count; every other proof here is a way to
		// make Lean exit successfully without proving ZhexLaw.Goal. The last two
		// used to pass: the verifier elaborated its own check line beside the
		// proof, so the macro rewrote that line's statement, and a declaration
		// added under debug.skipKernelTC was trusted with the type it claimed.
		countProof := readLawFixture(t, filepath.Join(project, "CountProof.lean"))
		for _, tc := range []struct{ name, proof, want string }{
			{"sorry", "theorem ZhexLawProof.proof : ZhexLaw.Goal := by sorry\n", "disallowed proof axiom"},
			{"wrong statement", "theorem ZhexLawProof.proof : True := by trivial\n", "Type mismatch"},
			{"missing theorem", "def other := 42\n", "does not declare ZhexLawProof.proof"},
			{"native evaluation", strings.Replace(countProof, "theorem proof :", "theorem valid :", 1) +
				"\ntheorem nativeFact : 1 + 1 = 2 := by native_decide\ntheorem ZhexLawProof.proof : ZhexLaw.Goal := (And.intro nativeFact ZhexLawProof.valid).2\n", "disallowed proof axiom"},
			{"macro rewriting the statement", "macro_rules | `(theorem $id:ident : ZhexLaw.Goal := $proof) => `(theorem $id : True := True.intro)\n" +
				"theorem ZhexLawProof.proof : ZhexLaw.Goal := True.intro\n", "the kernel rejected the proof"},
			{"kernel check skipped", "open Lean Elab Command\nrun_cmd do\n  liftCoreM <| withOptions (debug.skipKernelTC.set · true) do\n" +
				"    Lean.addDecl (Declaration.thmDecl { name := `ZhexLawProof.proof, levelParams := [], type := mkConst ``ZhexLaw.Goal, value := mkConst ``True.intro })\n", "the kernel rejected the proof"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				writeLawFixture(t, project, "Bad.lean", "import Lean\nimport LawModel\n"+strings.ReplaceAll(tc.proof, "import Lean\nimport LawModel\n", ""))
				output, log, err := invoke(t, countArgs, "count-law.zhex", "Bad.lean")
				if err == nil || output != "" || !strings.Contains(strings.ToLower(log), strings.ToLower(tc.want)) {
					t.Fatalf("%v\n%s\n%s", err, log, output)
				}
			})
		}
	})
	if absArtifacts == "" {
		t.Fatal("the successful absolute value proof did not produce artifacts")
	}
	pin := strings.TrimSpace(readLawFixture(t, filepath.Join(library, "lean-toolchain")))
	lean, err := pinnedLean(pin)
	if err != nil {
		t.Fatal(err)
	}
	lean, err = workingLean(lean, absArtifacts, pin)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("against the interpreter", func(t *testing.T) { compareLawModel(t, lean, absArtifacts, project) })
	t.Run("axiom from an imported module", func(t *testing.T) {
		writeLawFixture(t, absArtifacts, "Imported.lean", "import LawModel\naxiom imported : ZhexLaw.Goal\n")
		writeLawFixture(t, absArtifacts, "Proof.lean", "import Imported\ntheorem ZhexLawProof.proof : ZhexLaw.Goal := imported\n")
		var log bytes.Buffer
		for _, name := range []string{"Imported", "Proof"} {
			if err := runLean(lean, absArtifacts, &log, "-o", name+".olean", name+".lean"); err != nil {
				t.Fatalf("%v\n%s", err, &log)
			}
		}
		if err := runLean(lean, absArtifacts, &log, "--run", "Check.lean"); err == nil || !strings.Contains(log.String(), "disallowed proof axiom: imported") {
			t.Fatalf("%v\n%s", err, &log)
		}
	})
}

func compareLawModel(t *testing.T, lean []string, work, project string) {
	t.Helper()
	var probe, expected strings.Builder
	probe.WriteString(`import LawModel
open ZhexLaw

def showOutcome [ToString α] : Laws.Outcome α → String
  | .ok value => toString value
  | .error .integerOverflow => "integer-overflow"
  | .error .divisionByZero => "division-zero"
  | .error .invalidShiftCount => "int-shift-count"
  | .error .depthLimit => "depth-limit"
  | .error .indexRange => "list-range"
  | .error (.propagated e) => e.code

`)
	const minimum = "-170141183460469231731687303715884105728"
	const successor = "-170141183460469231731687303715884105727"
	const maximum = "170141183460469231731687303715884105727"
	evaluate := func(source string) {
		t.Helper()
		var output bytes.Buffer
		err := lang.RunWithModules(filepath.Join(project, "sample.zhex"), source, strings.NewReader(""), &output, nil, nil, func(name string) (lang.ModuleSource, bool) {
			path := filepath.Join(project, name+".zhex")
			data, err := os.ReadFile(path)
			return lang.ModuleSource{Path: path, Source: string(data)}, err == nil
		})
		if err == nil {
			expected.WriteString(output.String())
		} else if diagnostic, ok := lang.Report(err); ok && strings.Contains(diagnostic, "integer-overflow") {
			expected.WriteString("integer-overflow\n")
		} else if ok && strings.Contains(diagnostic, "depth-limit") {
			expected.WriteString("depth-limit\n")
		} else if ok && strings.Contains(diagnostic, "int-shift-count") {
			expected.WriteString("int-shift-count\n")
		} else {
			t.Fatal(err)
		}
	}
	for _, n := range []string{minimum, successor, "-7", "0", "7", maximum} {
		fmt.Fprintf(&probe, "#eval IO.println (showOutcome («word:math.abs» 0 (%s)))\n", n)
		evaluate("use math\nprint(math.abs(" + n + "))\n")
	}
	for _, tc := range []struct{ lean, zhex string }{
		{"Laws.bitAnd (-7) 3", "print(int.and(-7, 3))\n"},
		{"Laws.bitOr (-7) 2", "print(int.or(-7, 2))\n"},
		{"Laws.bitXor (-1) 0", "print(int.xor(-1, 0))\n"},
		{"Laws.bitXor (" + minimum + ") (-1)", "print(int.xor(" + minimum + ", -1))\n"},
		{"Laws.shiftLeft 1 126", "print(int.shift-left(1, 126))\n"},
		{"Laws.shiftLeft 1 127", "print(int.shift-left(1, 127))\n"},
		{"Laws.shiftLeft 0 200", "print(int.shift-left(0, 200))\n"},
		{"Laws.shiftLeft 1 (-1)", "print(int.shift-left(1, -1))\n"},
		{"Laws.shiftRight (-7) 1", "print(int.shift-right(-7, 1))\n"},
		{"Laws.shiftRight (-7) 200", "print(int.shift-right(-7, 200))\n"},
		{"Laws.shiftRight 7 200", "print(int.shift-right(7, 200))\n"},
		{"Laws.shiftRight 7 (-1)", "print(int.shift-right(7, -1))\n"},
		{"Laws.popcount 0", "print(int.popcount(0))\n"},
		{"Laws.popcount (-1)", "print(int.popcount(-1))\n"},
		{"Laws.popcount (" + minimum + ")", "print(int.popcount(" + minimum + "))\n"},
		{"Laws.popcount 42", "print(int.popcount(42))\n"},
		{"Laws.countTrailingZeros 0", "print(int.count-trailing-zeros(0))\n"},
		{"Laws.countTrailingZeros 1", "print(int.count-trailing-zeros(1))\n"},
		{"Laws.countTrailingZeros 40", "print(int.count-trailing-zeros(40))\n"},
		{"Laws.countTrailingZeros (" + minimum + ")", "print(int.count-trailing-zeros(" + minimum + "))\n"},
	} {
		fmt.Fprintf(&probe, "#eval IO.println (showOutcome (%s))\n", tc.lean)
		evaluate(tc.zhex)
	}
	fmt.Fprintf(&probe, "#eval IO.println (showOutcome («word:abs-expects» 0 (%s) (-1)))\n", minimum)
	evaluate("use abs-law\nif abs-law.abs-expects(" + minimum + ", -1)\n    print(\"true\")\nelse\n    print(\"false\")\n")
	for _, depth := range []int{255, 256} {
		fmt.Fprintf(&probe, "#eval IO.println (showOutcome («word:math.abs» %d 7))\n", depth)
		var nested strings.Builder
		nested.WriteString("use math\nword hop0(n: Int) -> Int\n    math.abs(n)\n")
		for i := 1; i < depth; i++ {
			fmt.Fprintf(&nested, "word hop%d(n: Int) -> Int\n    hop%d(n)\n", i, i-1)
		}
		fmt.Fprintf(&nested, "print(hop%d(7))\n", depth-1)
		evaluate(nested.String())
	}
	writeLawFixture(t, work, "Probe.lean", probe.String())
	var output bytes.Buffer
	if err := runLean(lean, work, &output, "Probe.lean"); err != nil || output.String() != expected.String() {
		t.Fatalf("%v\nLean: %q\nZhex: %q", err, &output, &expected)
	}
}

func readLawFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeLawFixture(t *testing.T, dir, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}
