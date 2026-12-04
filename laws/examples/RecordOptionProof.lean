import Lean
import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  unfold ZhexLaw.Goal
  intro input _
  refine ⟨true, rfl, ?_⟩
  intro _
  cases input with
  | none =>
    refine ⟨.none, ?_, ?_⟩ <;>
      simp [ZhexLaw.«word:nonnegative», ZhexLaw.«word:option-expects», ZhexLaw.«word:is-none»,
        Laws.enter, Laws.bind]
  | some value =>
    by_cases negative : value < 0
    · refine ⟨.none, ?_, ?_⟩ <;>
        simp [ZhexLaw.«word:nonnegative», ZhexLaw.«word:option-expects», ZhexLaw.«word:is-none»,
          Laws.enter, Laws.bind, negative]
    · refine ⟨.some value, ?_, ?_⟩ <;>
        simp [ZhexLaw.«word:nonnegative», ZhexLaw.«word:option-expects»,
          Laws.enter, Laws.bind, negative]

end ZhexLawProof
