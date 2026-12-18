package mailalert

import (
	"math"
	"strconv"
	"testing"
)

func TestAnswerDataRoundTrips(t *testing.T) {
	for _, ref := range []int64{1, 42, math.MaxInt64} {
		for _, useful := range []bool{true, false} {
			data := AnswerData(ref, useful)
			got, gotUseful, ok := ParseAnswer(data)
			if !ok || got != ref || gotUseful != useful {
				t.Fatalf("%q parses as %d, %v, %v; want %d, %v", data, got, gotUseful, ok, ref, useful)
			}
		}
	}
	if AnswerData(7, true) != "ma|7|y" || AnswerData(7, false) != "ma|7|n" {
		t.Fatalf("answer data %q / %q", AnswerData(7, true), AnswerData(7, false))
	}
}

// Callback data comes from Telegram, so anything a client can forge must parse as no answer.
func TestForgedAnswerDataIsNoAnswer(t *testing.T) {
	for _, data := range []string{
		"", "ma", "ma|", "ma||y", "ma|7", "ma|7|", "ma|7|x", "ma|7|y|extra", "xx|7|y",
		"ma|0|y", "ma|-7|y", "ma|+7|y", "ma|07|y", "ma| 7|y", "ma|7a|y",
		"ma|" + strconv.FormatUint(math.MaxUint64, 10) + "|y", "ma|99999999999999999999|n",
		"MA|7|y", "ma|7|Y",
	} {
		if ref, useful, ok := ParseAnswer(data); ok {
			t.Errorf("%q parsed as %d, %v", data, ref, useful)
		}
	}
}
