kv.Parse("a = 1; b=2 ") gives the keys "a " and " b" instead of "a" and "b".
Make Parse ignore spaces around keys, values and whole pairs, so "a=1; ;b=2" still skips the empty pair.
Spaces inside a value stay: "name = Ann Lee" gives "Ann Lee". A pair with an empty key, such as "=1" or " = 1", is an error.
