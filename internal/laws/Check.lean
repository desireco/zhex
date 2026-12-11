import Lean.Environment
import Lean.Replay
import Lean.Util.CollectAxioms

open Lean

/-- The axioms a proof may lean on, directly or through anything it imports. -/
def allowedAxioms : List Name := [``propext, ``Classical.choice, ``Quot.sound]

/--
The name the checker gives the ascription the kernel must accept:
`ZhexLaw.kernelChecked : ZhexLaw.Goal := ZhexLawProof.proof`.
-/
def checkedName : Name := `ZhexLaw.kernelChecked

/-- The axiom collector reads the environment and never modifies it. -/
instance : MonadEnv (ReaderT Environment (EIO Exception)) where
  getEnv := fun env => pure env
  modifyEnv f := withReader f (pure ())

/--
Check one compiled proof against its model, and report the proof's axioms.

The proof is loaded without its syntax extensions, so nothing it declared —
a macro, a notation, an instance — can change what this checker does. Every
declaration the proof module authored is then replayed through Lean's kernel
onto everything the proof imports, with the ascription above among them, and
only after the kernel accepts it are the proof's axioms read.
-/
def check : IO Unit := do
  let full ← importModules #[{ module := `LawModel }, { module := `Proof }] {}
  let some proofIdx := full.getModuleIdx? `Proof
    | throw (IO.userError "no compiled Proof module")
  let some modelIdx := full.getModuleIdx? `LawModel
    | throw (IO.userError "no compiled LawModel module")
  let some proofInfo := full.find? `ZhexLawProof.proof
    | throw (IO.userError "the proof does not declare ZhexLawProof.proof")
  if full.getModuleIdxFor? `ZhexLaw.Goal != some modelIdx then
    throw (IO.userError "ZhexLaw.Goal is not declared by LawModel")
  let params := proofInfo.levelParams
  let ascription : TheoremVal := {
    name := checkedName
    levelParams := params
    type := .const `ZhexLaw.Goal []
    value := .const `ZhexLawProof.proof (params.map .param)
  }
  let newConstants : Std.HashMap Name ConstantInfo :=
    full.constants.fold (fun acc name info =>
      if full.getModuleIdxFor? name == some proofIdx then acc.insert name info else acc) ∅
  let newConstants := newConstants.insert checkedName (.thmInfo ascription)
  -- Everything the proof imports stays as the base; only the proof module's
  -- own declarations are sent to the kernel again.
  let mut baseImports : Array Import := #[{ module := `LawModel }]
  if let some data := full.header.moduleData[proofIdx]? then
    for imp in data.imports do
      baseImports := baseImports.push imp
  let base ← importModules baseImports {}
  discard <| try
    base.toKernelEnv.replay newConstants
  catch e =>
    throw (IO.userError s!"the kernel rejected the proof: {e}")
  let mut axioms : Array Name := #[]
  for root in [`ZhexLawProof.proof, `ZhexLaw.Goal] do
    let found ← match ← EIO.toIO' ((Lean.collectAxioms root :
      ReaderT Environment (EIO Exception) (Array Name)).run full) with
      | .ok names => pure names
      | .error e => throw (IO.userError (← e.toMessageData.toString))
    for dep in found do
      if !axioms.contains dep then
        axioms := axioms.push dep
  for dep in axioms do
    if !allowedAxioms.contains dep then
      throw (IO.userError s!"disallowed proof axiom: {dep}")
  IO.println s!"Proof axioms: {axioms.toList}"

def main : IO Unit := do
  try
    check
  catch e =>
    IO.eprintln e.toString
    IO.Process.exit 1
