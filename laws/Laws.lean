namespace Laws

inductive Fault where
  | integerOverflow
  | divisionByZero
  | depthLimit
  deriving DecidableEq, Repr

abbrev Outcome (α : Type) := Except Fault α

def minInt : Int := -170141183460469231731687303715884105728
def maxInt : Int := 170141183460469231731687303715884105727

def inRange (n : Int) : Prop := minInt ≤ n ∧ n ≤ maxInt

instance (n : Int) : Decidable (inRange n) := by
  unfold inRange
  infer_instance

def bind (value : Outcome α) (next : α → Outcome β) : Outcome β :=
  match value with
  | .ok result => next result
  | .error fault => .error fault

def add (a b : Int) : Outcome Int :=
  let result := a + b
  if inRange result then .ok result else .error .integerOverflow

def sub (a b : Int) : Outcome Int :=
  let result := a - b
  if inRange result then .ok result else .error .integerOverflow

def mul (a b : Int) : Outcome Int :=
  let result := a * b
  if inRange result then .ok result else .error .integerOverflow

def div (a b : Int) : Outcome Int :=
  if b = 0 then
    .error .divisionByZero
  else
    let result := Int.tdiv a b
    if inRange result then .ok result else .error .integerOverflow

def rem (a b : Int) : Outcome Int :=
  if b = 0 then
    .error .divisionByZero
  else
    .ok (Int.tmod a b)

def modFloor (a b : Int) : Outcome Int :=
  if b = 0 then
    .error .divisionByZero
  else
    .ok (Int.fmod a b)

def enter (depth : Nat) (body : Nat → Outcome α) : Outcome α :=
  if depth < 256 then body (depth + 1) else .error .depthLimit

end Laws
