import Lean
import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  unfold ZhexLaw.Goal
  intro n _
  by_cases hOk : 0 ≤ n ∧ n ≤ 3
  · rcases hOk with ⟨hlo, hhi⟩
    refine ⟨true, ?_, ?_⟩
    · simp [ZhexLaw.«word:literal-requires», Laws.enter, Laws.bind, hlo, hhi]
    · intro _
      by_cases h0 : n = 0
      · subst h0
        refine ⟨255, ?_, ?_⟩ <;>
          simp [ZhexLaw.«word:literal», ZhexLaw.«word:literal-expects», Laws.enter, Laws.bind]
      · by_cases h1 : n = 1
        · subst h1
          refine ⟨384, ?_, ?_⟩ <;>
            simp [ZhexLaw.«word:literal», ZhexLaw.«word:literal-expects», Laws.enter, Laws.bind]
        · by_cases h2 : n = 2
          · subst h2
            refine ⟨165, ?_, ?_⟩ <;>
              simp [ZhexLaw.«word:literal», ZhexLaw.«word:literal-expects», Laws.enter, Laws.bind]
          · have h3 : n = 3 := by omega
            subst h3
            refine ⟨10000000, ?_, ?_⟩ <;>
              simp [ZhexLaw.«word:literal», ZhexLaw.«word:literal-expects», Laws.enter, Laws.bind]
  · refine ⟨false, ?_, by intro h; cases h⟩
    by_cases h1 : 0 ≤ n
    · have h2 : ¬(n ≤ 3) := by omega
      simp [ZhexLaw.«word:literal-requires», Laws.enter, Laws.bind, h1, h2]
    · simp [ZhexLaw.«word:literal-requires», Laws.enter, Laws.bind, h1]

end ZhexLawProof
