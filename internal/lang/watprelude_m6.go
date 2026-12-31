package lang

import (
	"fmt"
	"strings"
	"sync"
)

// watPreludeM6: collect splice helpers, one per element specialization.
// Each prechecks the million-element limit before appending anything, then
// copies the source list in order through the existing append helper.
var (
	watPreludeM6Once sync.Once
	watPreludeM6Val  string
)

func watPreludeM6() string {
	watPreludeM6Once.Do(func() {
		watPreludeM6Val = buildWatPreludeM6()
	})
	return watPreludeM6Val
}

func buildWatPreludeM6() string {
	var b strings.Builder
	b.WriteString("\n;; ---- collect splice helpers ----\n")
	for _, s := range []watSpec{watSpecI64, watSpecI32, watSpecRef} {
		b.WriteString(watListSpliceBody(s))
	}
	return b.String()
}

func watListSpliceBody(s watSpec) string {
	list, arr, appendFn := watSpecList(s), watSpecArr(s), watListAppend(s)
	return fmt.Sprintf(`
(func %[4]s (param $dst (ref %[1]s)) (param $src (ref %[1]s)) (result (ref %[1]s))
  (local $n i32)
  (local $i i32)
  (if (i32.gt_u (struct.get %[1]s $len (local.get $src))
                (i32.sub (i32.const 1000000) (struct.get %[1]s $len (local.get $dst))))
    (then (call $zhex_fail (i32.const 8))))
  (local.set $n (struct.get %[1]s $len (local.get $src)))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $dst (call %[3]s (local.get $dst)
        (array.get %[2]s (struct.get %[1]s $items (local.get $src)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.get $dst))
`, list, arr, appendFn, watListSplice(s))
}
