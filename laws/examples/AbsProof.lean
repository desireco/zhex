import Lean
import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  unfold ZhexLaw.Goal
  intro n inDomain
  refine ⟨decide (n ≠ Laws.minInt), rfl, ?_⟩
  intro eligible
  have notMinimum : n ≠ Laws.minInt := of_decide_eq_true eligible
  by_cases negative : n < 0
  · have inRange : Laws.inRange (-n) := by
      simp only [Laws.inRange, Laws.minInt, Laws.maxInt] at inDomain notMinimum ⊢
      omega
    have nonpositive : n ≤ 0 := by omega
    refine ⟨0 - n, ?_, ?_⟩
    · simp [ZhexLaw.«word:math.abs», Laws.enter, Laws.bind, negative, Laws.sub, inRange]
    · simp [ZhexLaw.«word:abs-expects», Laws.enter, Laws.bind,
        negative, nonpositive, Laws.sub, inRange]
  · refine ⟨n, ?_, ?_⟩
    · simp [ZhexLaw.«word:math.abs», Laws.enter, Laws.bind, negative]
    · simp [ZhexLaw.«word:abs-expects», Laws.enter, Laws.bind, negative]

end ZhexLawProof
