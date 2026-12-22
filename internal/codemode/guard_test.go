package codemode

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// Each of these asks a built-in, in one native call, for far more than any
// machine holds. Without the guard the first one ends the test binary with
// "fatal error: runtime: out of memory", which no recover can catch; with
// it each fails as a plain RangeError at once and the process lives on.
func TestHugeAllocationsFailPlainly(t *testing.T) {
	runtime.GC()
	for _, code := range []string{
		"const s = 'x'.repeat(1e12);\ns.length",
		"new ArrayBuffer(1e12)",
		"'x'.padStart(1e12)",
		"'x'.padEnd(1e12, 'ab')",
		"'x'.padStart(Infinity)",
		"new Uint8Array(1e12)",
		"new Float64Array(1e11)",
		"new BigInt64Array({length: 1e12})",
		"Uint8Array.from({length: 1e10})",
		"'x'.repeat(1e6).replaceAll('x', 'y'.repeat(1e6))",
		"'x'.repeat(1e6).replace(/x/g, \"$'\")",
		"'x'.repeat(1e6).replace(/(?=(x+))/g, '$1')",
		"const s = 'x'.repeat(1e6);\nnew Array(1e5).fill(s).join('')",
		"'ab'.repeat(5e5).split('b').join('x'.repeat(1e6))",
		"const s = 'x'.repeat(1e6);\nJSON.stringify(new Array(1e5).fill(s))",
		"const s = 'x'.repeat(1e6);\nString.raw({raw: new Array(1e5).fill(s)})",
		"Array.apply(null, {length: 1e9})",
		"Reflect.apply(Math.max, null, {length: 1e9})",
		"new Array(4294967295).map(x => 1)",
		"new Array(4294967295).sort()",
		"new Array(4294967295).fill(0)",
		"Array.from({length: 4294967295})",
		"[...new Array(1e9)]",
		"[].concat(new Array(4294967295))",
		"let a = [1];\nfor (let i = 0; i < 40; i++) a = [a, a];\na.flat(Infinity)",
		"new Uint8Array(1e8).join('x'.repeat(1000))",
		"const s = 'x'.repeat(1e6);\ntext(new Array(1e5).fill(s))",
	} {
		start := time.Now()
		r := run(t, &fakeTools{}, code, Limits{Time: 20 * time.Second})
		if !r.Failed() || !strings.HasPrefix(r.Err, "RangeError: ") || !strings.Contains(r.Err, "past the memory limit of 256 MB") {
			t.Errorf("%s:\n%+v", code, r)
			continue
		}
		if r.Line == 0 {
			t.Errorf("%s: no line in %+v", code, r)
		}
		if d := time.Since(start); d > 15*time.Second {
			t.Errorf("%s took %s", code, d)
		}
	}
	// the limit is the script's own: a smaller one refuses sooner
	r := run(t, &fakeTools{}, "'x'.repeat(1 << 20)", Limits{Memory: 1 << 20})
	if !r.Failed() || !strings.Contains(r.Err, "repeat would make a string of 1048576 characters, past the memory limit of 1 MB") {
		t.Fatalf("own limit: %+v", r)
	}
	// try and catch see the error, as any engine's RangeError
	r = run(t, &fakeTools{}, "try { 'x'.repeat(1e12) } catch (e) { text(e.name) }", Limits{})
	if r.Failed() || r.Output != "RangeError" {
		t.Fatalf("caught: %+v", r)
	}
	// a value too big to show at the end fails the same way
	r = run(t, &fakeTools{}, "const s = 'x'.repeat(1e6);\nnew Array(1e5).fill(s)", Limits{})
	if !r.Failed() || !strings.HasPrefix(r.Err, "RangeError: JSON.stringify would make") {
		t.Fatalf("last value: %+v", r)
	}
}

// The guarded built-ins still do what they did for every size a script
// really uses.
func TestGuardedBuiltinsStillWork(t *testing.T) {
	for code, want := range map[string]string{
		"'ab'.repeat(3)": "ababab",
		"'7'.padStart(3, '0') + '7'.padEnd(3) + '|'":                              "0077  |",
		"'a-b-c'.replace('-', '+')":                                               "a+b-c",
		"'a-b-c'.replaceAll('-', '$&$&')":                                         "a--b--c",
		"'key=val'.replace(/(\\w+)=(\\w+)/, '$2=$1')":                             "val=key",
		"'abc'.replace(/b/, \"[$`|$']\")":                                         "a[a|c]c",
		"'a,b,,c'.split(',').length + ' ' + 'abc'.split('').join('.')":            "4 a.b.c",
		"const a = [1, 2];\na.push(a);\na.join('-')":                              "1-2-",
		"String([1, [2, [3, null]], 'x'])":                                        "1,2,3,,x",
		"[1, 2, 3].map(x => x * 2).concat([7], 8).join()":                         "2,4,6,7,8",
		"[[1, [2]], [3]].flat(Infinity).length":                                   "3",
		"Math.max.apply(null, [1, 5, 2]) + Reflect.apply(Math.min, null, [4, 3])": "8",
		"[...[1, 2], ...new Set([3])].length":                                     "3",
		"Array.from({length: 3}, (_, i) => i).join('')":                           "012",
		"String.raw`a${1}b\\n`":                                                   "a1b\\n",
		"const u = new Uint8Array(4);\n[u instanceof Uint8Array, u.constructor === Uint8Array, u.length, Uint8Array.BYTES_PER_ELEMENT].join()": "true,true,4,1",
		"class B extends Uint8Array {}\nconst b = new B(2);\n[b instanceof B, b instanceof Uint8Array, b.length].join()":                       "true,true,2",
		"[new ArrayBuffer(8).byteLength, new Uint16Array(new ArrayBuffer(8), 2, 1).length, Float64Array.from([1, 2]).join('/')].join()":        "8,1,1/2",
		"new Uint8Array([1, 2, 3]).subarray(1).join()":                                      "2,3",
		"JSON.stringify({a: [1, 'x'], b: {c: true}})":                                       `{"a":[1,"x"],"b":{"c":true}}`,
		"JSON.stringify({a: 1, b: 2, c: 3}, ['c', 'a'])":                                    `{"c":3,"a":1}`,
		"JSON.stringify({a: 1, b: 'x'}, (k, v) => typeof v === 'number' ? v + 1 : v)":       `{"a":2,"b":"x"}`,
		"JSON.stringify([1, {a: 2}], null, 1)":                                              "[\n 1,\n {\n  \"a\": 2\n }\n]",
		"JSON.stringify({toJSON() { return 'j' }})":                                         `"j"`,
		"[typeof JSON.stringify(undefined), JSON.stringify.name, 'x'.repeat.length].join()": "undefined,stringify,1",
	} {
		r := run(t, &fakeTools{}, code, Limits{})
		if r.Failed() || r.Output != want {
			t.Errorf("%s:\n got %q (%s)\nwant %q", code, r.Output, r.Message(), want)
		}
	}
}
