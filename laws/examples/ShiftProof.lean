import LawModel

namespace ZhexLawProof

/- An honest attempt at the wrong law. `int.shift-right` floors —
   `shift-right(-1, 1)` is `-1`, while `-1 / 2` truncates to `0` — so no
   witness survives the negative odd inputs, and the proof cannot close. -/
theorem proof : ZhexLaw.Goal := by
  unfold ZhexLaw.Goal
  intro n _
  refine ⟨true, rfl, ?_⟩
  intro _
  refine ⟨n / 2, ?_, ?_⟩
  · simp [ZhexLaw.«word:half-shift», Laws.enter, Laws.bind, Laws.shiftRight]
  · simp [ZhexLaw.«word:half-expects», Laws.enter, Laws.bind, Laws.div]

end ZhexLawProof
