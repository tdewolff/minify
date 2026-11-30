package html

import (
	"testing"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/test"
)

func TestSliceCapN1(t *testing.T) {
	// Spare capacity so NewInputBytes plants a temporary NULL without realloc.
	buf := make([]byte, 10, 20)
	copy(buf, "abcdefghij")
	z := parse.NewInputBytes(buf)
	defer z.Restore()

	full := z.Bytes()
	test.That(t, len(full) == 10)

	// Zero-capped token as Shift would return: "cde" at offset 2.
	data := full[2:5:5]
	test.That(t, string(data) == "cde")
	test.That(t, cap(data) == 3)

	got := sliceCapN1(z, 2, data)
	test.That(t, string(got) == "cde")
	// Exactly one spare byte for nested NewInputBytes NULL terminator.
	test.That(t, cap(got) == len(data)+1)
	test.That(t, &got[0] == &full[2])

	// Token at very end of document (no trailing byte for NULL): returned unchanged.
	atEnd := full[7:10:10]
	gotEnd := sliceCapN1(z, 7, atEnd)
	test.That(t, cap(gotEnd) == len(atEnd))
	test.That(t, &gotEnd[0] == &atEnd[0])

	// Empty data: returned as-is.
	empty := sliceCapN1(z, 0, nil)
	test.That(t, len(empty) == 0)
	empty2 := sliceCapN1(z, 0, []byte{})
	test.That(t, len(empty2) == 0)

	// Offset out of range: fall back to data unchanged.
	oob := sliceCapN1(z, 100, data)
	test.That(t, &oob[0] == &data[0])
	test.That(t, cap(oob) == cap(data))

	neg := sliceCapN1(z, -1, data)
	test.That(t, &neg[0] == &data[0])

	// offset+len exceeds full: fall back.
	tooLong := sliceCapN1(z, 8, data) // 8+3 > 10
	test.That(t, &tooLong[0] == &data[0])

	// Address mismatch: same length/content, different backing.
	other := []byte("cde")
	mismatch := sliceCapN1(z, 2, other)
	test.That(t, &mismatch[0] == &other[0])
	test.That(t, cap(mismatch) == cap(other))
}
