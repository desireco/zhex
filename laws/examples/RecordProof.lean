import Lean
import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  unfold ZhexLaw.Goal
  intro limit _
  refine ⟨true, rfl, ?_⟩
  intro _
  by_cases negative : limit.«field:remaining» < 0
  · refine ⟨⟨limit.«field:active», 0⟩, ?_, ?_⟩ <;>
      simp [ZhexLaw.«word:record-limits.normalize», ZhexLaw.«word:normalize-expects»,
        Laws.enter, Laws.bind, negative]
  · refine ⟨limit, ?_, ?_⟩ <;>
      simp [ZhexLaw.«word:record-limits.normalize», ZhexLaw.«word:normalize-expects»,
        Laws.enter, Laws.bind, negative]

end ZhexLawProof
