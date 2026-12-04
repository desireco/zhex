import Lean
import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  unfold ZhexLaw.Goal
  intro n _
  refine ⟨true, rfl, ?_⟩
  intro _
  by_cases negative : n < 0
  · refine ⟨0, ?_, ?_⟩
    · simp [ZhexLaw.«word:counts.clamp-count», Laws.enter, Laws.bind, negative]
    · simp [ZhexLaw.«word:clamp-expects», Laws.enter, Laws.bind, negative]
  · have nonnegative : 0 ≤ n := by omega
    refine ⟨n, ?_, ?_⟩
    · simp [ZhexLaw.«word:counts.clamp-count», Laws.enter, Laws.bind, negative]
    · simp [ZhexLaw.«word:clamp-expects», Laws.enter, Laws.bind, negative, nonnegative]

end ZhexLawProof
