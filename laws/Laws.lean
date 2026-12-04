namespace Laws

structure ZError where
  code : String
  message : String
  deriving DecidableEq, Repr

inductive Result (α : Type) where
  | ok (value : α)
  | err (error : ZError)
  deriving DecidableEq, Repr

def Result.toOption : Result α → Option α
  | .ok v => .some v
  | .err _ => .none

inductive Fault where
  | integerOverflow
  | divisionByZero
  | invalidShiftCount
  | depthLimit
  | propagated (error : ZError)
  deriving DecidableEq, Repr

abbrev Outcome (α : Type) := Except Fault α

def minInt : Int := -170141183460469231731687303715884105728
def maxInt : Int := 170141183460469231731687303715884105727
def two127 : Nat := 170141183460469231731687303715884105728
def two128 : Int := 340282366920938463463374607431768211456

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

def toU128 (a : Int) : Nat :=
  (Int.fmod a two128).toNat

def fromU128 (u : Nat) : Int :=
  if u < two127 then (u : Int) else (u : Int) - two128

def bitAnd (a b : Int) : Outcome Int :=
  .ok (fromU128 (Nat.land (toU128 a) (toU128 b)))

def bitOr (a b : Int) : Outcome Int :=
  .ok (fromU128 (Nat.lor (toU128 a) (toU128 b)))

def bitXor (a b : Int) : Outcome Int :=
  .ok (fromU128 (Nat.xor (toU128 a) (toU128 b)))

def shiftLeft (a n : Int) : Outcome Int :=
  if n < 0 then
    .error .invalidShiftCount
  else if a = 0 then
    .ok 0
  else if n ≥ 128 then
    .error .integerOverflow
  else
    let result := a * ((2 ^ n.toNat : Nat) : Int)
    if inRange result then .ok result else .error .integerOverflow

def shiftRight (a n : Int) : Outcome Int :=
  if n < 0 then
    .error .invalidShiftCount
  else if n ≥ 128 then
    if a < 0 then .ok (-1) else .ok 0
  else
    .ok (Int.fdiv a ((2 ^ n.toNat : Nat) : Int))

def popcountAux : Nat → Nat → Nat
  | 0, _ => 0
  | fuel + 1, u => (u % 2) + popcountAux fuel (u / 2)

def popcount (a : Int) : Outcome Int :=
  .ok ((popcountAux 128 (toU128 a) : Nat) : Int)

def ctzAux : Nat → Nat → Nat
  | 0, _ => 0
  | fuel + 1, u => if u % 2 = 1 then 0 else 1 + ctzAux fuel (u / 2)

def countTrailingZeros (a : Int) : Outcome Int :=
  let u := toU128 a
  if u = 0 then .ok 128 else .ok ((ctzAux 128 u : Nat) : Int)

def enter (depth : Nat) (body : Nat → Outcome α) : Outcome α :=
  if depth < 256 then body (depth + 1) else .error .depthLimit

def forRangeAux : Nat → Int → α → (Int → α → Outcome α) → Outcome α
  | 0, _, acc, _ => .ok acc
  | count + 1, current, acc, step =>
    bind (step current acc) (fun next => forRangeAux count (current + 1) next step)

def forRange (start end_ : Int) (init : α) (step : Int → α → Outcome α) : Outcome α :=
  if start < end_ then
    forRangeAux (end_ - start).toNat start init step
  else
    .ok init

def tryResult (r : Result α) : Outcome α :=
  match r with
  | .ok v => .ok v
  | .err e => .error (.propagated e)

def catchResult (r : Result α) (handler : ZError → Outcome α) : Outcome α :=
  match r with
  | .ok v => .ok v
  | .err e => handler e

def finishExplicitResult (out : Outcome (Result α)) : Outcome (Result α) :=
  match out with
  | .ok r => .ok r
  | .error (.propagated e) => .ok (.err e)
  | .error f => .error f

def finishInferredResult (out : Outcome α) : Outcome (Result α) :=
  match out with
  | .ok v => .ok (.ok v)
  | .error (.propagated e) => .ok (.err e)
  | .error f => .error f

end Laws
