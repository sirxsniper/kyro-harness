package codemode

import (
	"fmt"

	"github.com/dop251/goja"
)

// The interrupt that stops a script lands only between its instructions,
// and the memory limit is checked every 25 ms from the outside. A built-in
// that makes a string, buffer or list of a size it is told runs as one
// native call, so 'x'.repeat(1e12) would ask Go for a terabyte and end the
// whole process before either could act. guardJS puts a check in front of
// each such built-in: when what it would make passes the memory limit, it
// throws a RangeError instead, as an engine does past its own limits.
//
// Strings count two bytes a character, the most the interpreter keeps;
// list items count 16 bytes, a value's own size.
const guardJS = `(function (maxChars, maxBytes, maxItems, mb) {
"use strict";
const apply = Reflect.apply, construct = Reflect.construct, defineProperty = Object.defineProperty,
	descriptor = Object.getOwnPropertyDescriptor, names = Object.getOwnPropertyNames,
	symbols = Object.getOwnPropertySymbols, prototypeOf = Object.getPrototypeOf, setPrototypeOf = Object.setPrototypeOf,
	isArray = Array.isArray, Str = String, Num = Number, trunc = Math.trunc,
	RangeErr = RangeError, TypeErr = TypeError, RegExpC = RegExp, ArrayBufferC = ArrayBuffer, SetC = Set, MapC = Map,
	SP = String.prototype, indexOf = SP.indexOf, exec = RegExp.prototype.exec,
	setHas = Set.prototype.has, setAdd = Set.prototype.add, setDelete = Set.prototype.delete,
	mapGet = Map.prototype.get, mapSet = Map.prototype.set, stringify = JSON.stringify;
const limit = "past the memory limit of " + mb + " MB a script may use";
const fail = (msg) => { throw new RangeErr(msg) };
const tooLong = (what, n) => fail(what + " would make a string of " + n + " characters, " + limit);
const tooBig = (what, n) => fail(what + " would take " + n + " bytes, " + limit);
const tooMany = (what, n) => fail(what + " on " + n + " items is " + limit);
const toInt = (x) => { const n = Num(x); return n !== n ? 0 : trunc(n) };
const lengthOf = (o) => {
	if (typeof o === "string") return o.length;
	if (o === null || (typeof o !== "object" && typeof o !== "function")) return 0;
	return toInt(o.length);
};
// wrap puts check in front of obj[key]; check sees this and the arguments
// and throws to refuse the call.
const wrap = (obj, key, check) => {
	const d = descriptor(obj, key);
	if (!d || typeof d.value !== "function") return;
	const orig = d.value;
	const f = { [key](...args) { check(this, args); return apply(orig, this, args) } }[key];
	defineProperty(f, "length", { value: orig.length });
	defineProperty(obj, key, { value: f, writable: d.writable, enumerable: d.enumerable, configurable: d.configurable });
};

// countMatches counts where pat matches s, stopping once past stop.
const countMatches = (s, pat, stop) => {
	let c = 0;
	if (typeof pat === "string") {
		if (pat === "") return s.length + 1;
		for (let i = apply(indexOf, s, [pat]); i !== -1; i = apply(indexOf, s, [pat, i + pat.length])) {
			if (++c > stop) return c;
		}
		return c;
	}
	const re = new RegExpC(pat.source, pat.flags.replace(/[gy]/g, "") + "g");
	for (let m = apply(exec, re, [s]); m !== null; m = apply(exec, re, [s])) {
		if (++c > stop) return c;
		if (m[0] === "") re.lastIndex++;
	}
	return c;
};

wrap(SP, "repeat", (t, a) => {
	if (t === null || t === undefined) return;
	const n = toInt(a[0]), len = Str(t).length * n;
	if (n > 0 && n !== Infinity && len > maxChars) tooLong("repeat", len);
});
for (const key of ["padStart", "padEnd"]) {
	wrap(SP, key, (t, a) => {
		if (t === null || t === undefined || (a[1] !== undefined && Str(a[1]) === "")) return;
		const n = toInt(a[0]);
		if (n > maxChars) tooLong(key, n);
	});
}
// A replacement string adds its own length for each match, the match or
// a group for $& or $1 (all of them together at most the string, as
// matches do not overlap), and the text before or after the match for the
// two patterns that name it.
for (const key of ["replace", "replaceAll"]) {
	wrap(SP, key, (t, a) => {
		const pat = a[0], rep = a[1];
		if (t === null || t === undefined || typeof rep === "function") return;
		const isRe = pat instanceof RegExpC;
		if (!isRe && pat !== null && (typeof pat === "object" || typeof pat === "function")) return;
		const s = Str(t), r = Str(rep), n = s.length;
		let groups = 0, sides = 0;
		for (let i = apply(indexOf, r, ["$"]); i !== -1 && i < r.length - 1; i = apply(indexOf, r, ["$", i + 1])) {
			const c = r[i + 1];
			if (c === "$") i++;
			else if (c === "&" || c === "<" || (c >= "0" && c <= "9")) groups++;
			else if (c === "\x60" || c === "'") sides++;
		}
		// a group in a lookaround can reach past its match
		if (isRe && /\(\?<?[=!]/.test(pat.source)) { sides += groups; groups = 0 }
		const base = n + groups * n, each = r.length + sides * n;
		const global = key === "replaceAll" || (isRe && pat.global);
		let count = global ? n + 1 : 1;
		if (base + count * each <= maxChars) return;
		if (base > maxChars) tooLong(key, base);
		// count the matches, only as far as the most the limit allows
		if (global) count = countMatches(s, isRe ? pat : Str(pat), trunc((maxChars - base) / each));
		if (base + count * each > maxChars) tooLong(key, base + count * each);
	});
}
wrap(SP, "split", (t, a) => {
	const sep = a[0];
	if (t === null || t === undefined || sep === undefined || sep === null) return;
	const s = Str(t);
	if (s.length < maxItems || (a[1] !== undefined && (a[1] >>> 0) <= maxItems)) return;
	const isRe = sep instanceof RegExpC;
	if (!isRe && (typeof sep === "object" || typeof sep === "function")) return;
	const n = countMatches(s, isRe ? sep : Str(sep), maxItems) + 1;
	if (n > maxItems) tooMany("split", n);
});
wrap(String, "raw", (t, a) => {
	const raw = a[0] === null || a[0] === undefined ? undefined : a[0].raw;
	const n = lengthOf(raw);
	if (n > maxItems) tooMany("String.raw", n);
	let total = 0;
	for (let i = 0; i < n; i++) {
		total += Str(raw[i]).length + (i + 1 < n && i + 1 < a.length ? Str(a[i + 1]).length : 0);
		if (total > maxChars) tooLong("String.raw", total);
	}
});

// Lists: a method on a list longer than maxItems is refused, as is a join
// whose parts add up to more than maxChars. joining holds the lists being
// measured, so a list inside itself is joined as the engine does it.
const joining = new SetC();
const joinCheck = (key, t, sep) => {
	const n = lengthOf(t);
	if (n > maxItems) tooMany(key, n);
	if (t === null || typeof t !== "object" || apply(setHas, joining, [t])) return;
	let total = n > 0 ? (n - 1) * sep.length : 0;
	if (total > maxChars) tooLong(key, total);
	apply(setAdd, joining, [t]);
	try {
		for (let i = 0; i < n; i++) {
			const v = t[i];
			if (v === undefined || v === null) continue;
			total += typeof v === "string" ? v.length : typeof v === "number" || typeof v === "boolean" ? 24 : Str(v).length;
			if (total > maxChars) tooLong(key, total);
		}
	} finally {
		apply(setDelete, joining, [t]);
	}
};
// flatCount is how many items flat(depth) makes of arr. A list met again
// at the same depth is counted once, so lists that hold the same list many
// times are counted at once.
const flatCount = (arr, depth, seen) => {
	const known = apply(mapGet, seen, [arr]);
	if (known !== undefined && known[0] === depth) return known[1];
	const n = lengthOf(arr);
	let total = 0;
	for (let i = 0; i < n; i++) {
		const v = arr[i];
		total += depth > 0 && isArray(v) ? flatCount(v, depth - 1, seen) : 1;
		if (total > maxItems) tooMany("flat", total);
	}
	apply(mapSet, seen, [arr, [depth, total]]);
	return total;
};
const AP = Array.prototype;
for (const key of [...names(AP), ...symbols(AP)]) {
	if (key === "constructor" || key === "length") continue;
	const label = typeof key === "symbol" ? "iteration" : key;
	wrap(AP, key, (t, a) => {
		if (key === "join") return joinCheck(key, t, a[0] === undefined ? "," : Str(a[0]));
		if (key === "toLocaleString") return joinCheck(key, t, ",");
		const n = lengthOf(t);
		if (n > maxItems) tooMany(label, n);
		if (key === "concat") {
			let total = n;
			for (const v of a) {
				total += isArray(v) ? lengthOf(v) : 1;
				if (total > maxItems) tooMany(key, total);
			}
		}
		if (key === "flat") {
			const d = a[0] === undefined ? 1 : toInt(a[0]);
			flatCount(t, d, new MapC());
		}
	});
}
wrap(Array, "from", (t, a) => {
	const n = lengthOf(a[0]);
	if (n > maxItems) tooMany("Array.from", n);
});
wrap(Function.prototype, "apply", (t, a) => {
	const n = lengthOf(a[1]);
	if (n > maxItems) tooMany("apply", n);
});
wrap(Reflect, "apply", (t, a) => {
	const n = lengthOf(a[2]);
	if (n > maxItems) tooMany("Reflect.apply", n);
});
wrap(Reflect, "construct", (t, a) => {
	const n = lengthOf(a[1]);
	if (n > maxItems) tooMany("Reflect.construct", n);
});

// Buffers: each constructor is put behind one that measures what it would
// allocate. It shares the prototype and the static methods of the real one,
// so instanceof, constructor, subclasses and from work as before.
const bytes = (x, size) => {
	if (x === null || x === undefined) return 0;
	if (typeof x !== "object" && typeof x !== "function") return toInt(x) * size;
	if (x instanceof ArrayBufferC) return 0;
	return lengthOf(x) * size;
};
const TA = prototypeOf(Int8Array);
for (const name of ["ArrayBuffer", "Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array",
	"Int32Array", "Uint32Array", "Float16Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array"]) {
	const C = globalThis[name];
	if (typeof C !== "function") continue;
	const size = name === "ArrayBuffer" ? 1 : C.BYTES_PER_ELEMENT;
	const P = function (...args) {
		if (new.target === undefined) throw new TypeErr("Constructor " + name + " requires 'new'");
		const n = name === "ArrayBuffer" ? toInt(args[0]) : bytes(args[0], size);
		if (n > maxBytes) tooBig("new " + name, n);
		return construct(C, args, new.target === P ? C : new.target);
	};
	setPrototypeOf(P, C);
	defineProperty(P, "prototype", { value: C.prototype, writable: false, enumerable: false, configurable: false });
	defineProperty(P, "name", { value: name });
	defineProperty(P, "length", { value: C.length });
	defineProperty(C.prototype, "constructor", { value: P, writable: true, enumerable: false, configurable: true });
	defineProperty(globalThis, name, { value: P, writable: true, enumerable: false, configurable: true });
}
wrap(TA, "from", (t, a) => {
	const n = bytes(a[0], (t && t.BYTES_PER_ELEMENT) || 8);
	if (n > maxBytes) tooBig("from", n);
});
for (const key of ["join", "toLocaleString"]) {
	wrap(TA.prototype, key, (t, a) => {
		const n = lengthOf(t), sep = key === "join" && a[0] !== undefined ? Str(a[0]) : ",";
		const total = n * 24 + (n > 0 ? (n - 1) * sep.length : 0);
		if (total > maxChars) tooLong(key, total);
	});
}

// JSON.stringify writes everything it reaches in one call, a list holding
// one long string many times included. A replacer counts as it goes and
// stops it past the limit; the user's own replacer runs first, and a list
// of keys is applied after a counting pass.
const maxDepth = 10000;
const counter = (user, gap) => {
	let total = 0;
	const depth = new MapC();
	return function (k, v) {
		if (user) v = apply(user, this, [k, v]);
		const d = (apply(mapGet, depth, [this]) || 0) + 1;
		if (d > maxDepth) fail("JSON.stringify went more than " + maxDepth + " levels deep");
		if (v !== null && typeof v === "object") apply(mapSet, depth, [v, d]);
		total += Str(k).length + 4 + gap * d + (typeof v === "string" ? v.length : 24);
		if (total > maxChars) tooLong("JSON.stringify", total);
		return v;
	};
};
const gapOf = (space) => {
	if (space instanceof Num || typeof space === "number") return Math.max(0, Math.min(10, toInt(space)));
	if (space instanceof Str || typeof space === "string") return Math.min(10, Str(space).length);
	return 0;
};
defineProperty(JSON, "stringify", {
	value: { stringify(value, replacer, space) {
		const gap = gapOf(space);
		if (isArray(replacer)) {
			apply(stringify, JSON, [value, counter(undefined, gap), space]);
			return apply(stringify, JSON, [value, replacer, space]);
		}
		return apply(stringify, JSON, [value, counter(typeof replacer === "function" ? replacer : undefined, gap), space]);
	} }.stringify,
	writable: true, enumerable: false, configurable: true,
});
})`

// guard puts the checks of guardJS in front of the built-ins of s's
// interpreter.
func (s *script) guard() error {
	prg, err := goja.Compile("guard.js", guardJS, true)
	if err != nil {
		return err
	}
	v, err := s.vm.RunProgram(prg)
	if err != nil {
		return err
	}
	install, ok := goja.AssertFunction(v)
	if !ok {
		return fmt.Errorf("the guard is not a function")
	}
	mem := s.lim.Memory
	_, err = install(goja.Undefined(), s.vm.ToValue(mem/2), s.vm.ToValue(mem), s.vm.ToValue(mem/16), s.vm.ToValue(mem>>20))
	return err
}
