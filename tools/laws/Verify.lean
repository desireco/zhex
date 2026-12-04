import Lean
import LawModel
import Proof

open Lean Elab Command

theorem checkedLaw : ZhexLaw.Goal := ZhexLawProof.proof

run_cmd do
  let axioms ← collectAxioms ``checkedLaw
  let allowed : List Name := [``propext, ``Classical.choice, ``Quot.sound]
  for dependency in axioms do
    unless allowed.contains dependency do
      throwError "disallowed proof axiom: {dependency}"
  logInfo m!"Proof axioms: {axioms.toList}"
