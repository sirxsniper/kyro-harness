package permission

import "testing"

// A word Kyro cannot read ($x, $1) where find, sed, sort, dd, tar or awk
// take an option may be that option: find -delete, sed -i, sort -o, dd of=,
// tar -C, gawk -iinplace. Words that start with text written out, option
// values and throwaway variables are read as before.
func TestUnknownWordsInOptionPlaces(t *testing.T) {
	c := notesChecker()
	notAllowed(t, c,
		`find /home/sam $x`,
		`find /home/sam $1`,
		`find . -name '*.py' $x`,
		`find $x`,
		`sed $x s/a/b/ /home/sam/.bashrc`,
		`sed -n 1p notes/a.py "$f"`,
		`sed "$x" s/a/b/ /home/sam/.bashrc`,
		`sort $x /etc/hosts`,
		`sort -o"$f" /etc/hosts`,
		`dd $x`,
		`dd if=/etc/hosts "$x"`,
		`tar $x`,
		`tar -xf x.tar $x`,
		`awk $x notes/a.py`,
		`awk "$prog" notes/a.py`,
		`awk -F, $x '{print}' notes/a.py`,
	)
	allowed(t, c,
		`find . -name "$x"`,
		`find . -name '*.py' -newer "$f"`,
		`find . -type f -name "$x" -print`,
		`find "$KYRO_TMP" -name x`,
		`sed -n "${n}p" notes/a.py`,
		`sed -n "1,${n}p" notes/a.py`,
		`sed "s/$a/$b/" notes/a.py`,
		`sed -e "$x" notes/a.py`,
		`sort -u notes/a.txt`,
		`sort -t, -k "$k" notes/a.txt`,
		`dd if="$f" bs=1 count=10 of=/dev/null`,
		`tar -tf x.tar`,
		`tar -C "$KYRO_TMP" -xf x.tar`,
		`awk '{print $1}' notes/a.py`,
		`awk -v n="$n" 'NR==n' notes/a.py`,
		`awk -F: '{print $1}' /etc/passwd`,
		`awk '{print}' "$f"`,
		`awk -f prog.awk "$f"`,
		`d=$(mktemp -d); find "$d" -name x; sort "$d/a"; sed -n p "$d/a"; rm -rf "$d"`,
	)
}
