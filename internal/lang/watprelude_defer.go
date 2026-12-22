package lang

// The defer stack (#348): a per-invocation frame of deferred thunk closures,
// drained LIFO at word exit. The frame is allocated lazily on the first
// executed defer; $zhex_defer_run treats a null frame as nothing to drain.
// The thunk type, the frame type, the push helper (amortized doubling, floor
// 4, mirroring $zhex_buffer_push), and the run helper (pop, clear the slot so
// the closure releases, call_ref the thunk through the closure's $fn) are
// fixed per module and emitted ahead of every program. The emitter references
// them by these pinned spellings; emitted after the M4 prelude so
// $zhex_closure and $zhex_arr_ref are in scope.
const (
	watTypeDeferThunk = "$zhex_defer_thunk"
	watTypeDeferFrame = "$zhex_defer_frame"
	watDeferFrameNew  = "$zhex_defer_frame_new"
	watDeferPush      = "$zhex_defer_push"
	watDeferRun       = "$zhex_defer_run"
)

var watPreludeDefer = `
;; zhex wasm runtime prelude: defer stack (#348)
(type $zhex_defer_thunk (func (param (ref $zhex_closure))))
(type $zhex_defer_frame
  (struct (field $thunks (mut (ref null $zhex_arr_ref))) (field $len (mut i32))))

(func $zhex_defer_frame_new (result (ref $zhex_defer_frame))
  (struct.new $zhex_defer_frame (array.new_default $zhex_arr_ref (i32.const 0)) (i32.const 0)))

;; push appends one deferred closure, doubling the backing array when it is
;; full (four at first): registering n defers copies O(n) in total.
(func $zhex_defer_push (param $f (ref $zhex_defer_frame)) (param $clo (ref $zhex_closure))
  (local $old (ref null $zhex_arr_ref))
  (local $n i32)
  (local $cap i32)
  (local $fresh (ref null $zhex_arr_ref))
  (local $i i32)
  (local.set $n (struct.get $zhex_defer_frame $len (local.get $f)))
  (local.set $old (struct.get $zhex_defer_frame $thunks (local.get $f)))
  (local.set $cap (array.len (ref.as_non_null (local.get $old))))
  (if (i32.lt_u (local.get $n) (local.get $cap))
    (then
      (array.set $zhex_arr_ref (ref.as_non_null (local.get $old)) (local.get $n) (local.get $clo))
      (struct.set $zhex_defer_frame $len (local.get $f) (i32.add (local.get $n) (i32.const 1))))
    (else
      (if (i32.lt_u (local.get $cap) (i32.const 4))
        (then (local.set $cap (i32.const 4)))
        (else (local.set $cap (i32.add (local.get $cap) (local.get $cap)))))
      (local.set $fresh (array.new_default $zhex_arr_ref (local.get $cap)))
      (block $copied
        (loop $copy
          (br_if $copied (i32.ge_u (local.get $i) (local.get $n)))
          (array.set $zhex_arr_ref (local.get $fresh) (local.get $i)
            (array.get $zhex_arr_ref (ref.as_non_null (local.get $old)) (local.get $i)))
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $copy)))
      (array.set $zhex_arr_ref (local.get $fresh) (local.get $n) (local.get $clo))
      (struct.set $zhex_defer_frame $thunks (local.get $f) (local.get $fresh))
      (struct.set $zhex_defer_frame $len (local.get $f) (i32.add (local.get $n) (i32.const 1))))))

;; run drains the frame LIFO: each pop clears its slot (releasing the
;; closure) and call_refs the deferred thunk, which invokes the target and
;; handles its catch. A null frame (a hasDefer word that never executed a
;; defer) is a no-op. A trap inside a thunk aborts without unwinding — the
;; documented wasm limitation.
(func $zhex_defer_run (param $f (ref null $zhex_defer_frame))
  (local $g (ref $zhex_defer_frame))
  (local $n i32)
  (local $arr (ref null $zhex_arr_ref))
  (local $clo (ref null $zhex_closure))
  (local $fn (ref null $zhex_defer_thunk))
  (if (ref.is_null (local.get $f))
    (then (return)))
  (local.set $g (ref.as_non_null (local.get $f)))
  (block $done
    (loop $drain
      (local.set $n (struct.get $zhex_defer_frame $len (local.get $g)))
      (br_if $done (i32.eqz (local.get $n)))
      (local.set $n (i32.sub (local.get $n) (i32.const 1)))
      (struct.set $zhex_defer_frame $len (local.get $g) (local.get $n))
      (local.set $arr (struct.get $zhex_defer_frame $thunks (local.get $g)))
      (local.set $clo (ref.cast (ref $zhex_closure)
        (array.get $zhex_arr_ref (ref.as_non_null (local.get $arr)) (local.get $n))))
      (array.set $zhex_arr_ref (ref.as_non_null (local.get $arr)) (local.get $n) (ref.null eq))
      (local.set $fn (ref.cast (ref $zhex_defer_thunk)
        (struct.get $zhex_closure $fn (ref.as_non_null (local.get $clo)))))
      (call_ref $zhex_defer_thunk
        (ref.as_non_null (local.get $clo))
        (local.get $fn))
      (br $drain))))
`
