package commands

import "testing"

func TestCalculateChatExpression(t *testing.T) {
	cases := map[string]string{
		"1 + 2 * 3":           "7",
		"2 ** 3 ** 2":         "512",
		"5 & 3":               "1",
		"~0":                  "-1",
		"1 << 4":              "16",
		"-8 >> 2":             "-2",
		"1 <<< 2":             "4",
		"25 |> sqrt":          "5",
		"sqrt <| 25":          "5",
		"25 |> sqrt |> round": "5",
		"2 <<< 3 <| double":   "32",
		"double <| 2 <<< 3":   "32",
		"clamp(12, 0, 10)":    "10",
	}
	for expression, expected := range cases {
		t.Run(expression, func(t *testing.T) {
			actual, ok := calculateChatExpression(expression)
			if !ok || actual != expected {
				t.Fatalf("got (%q, %v), want (%q, true)", actual, ok, expected)
			}
		})
	}
}

func TestCalculateChatExpressionRejectsInvalidInput(t *testing.T) {
	for _, expression := range []string{"hello everyone", "42", "1.5 & 1", "1 << 2.5", "sqrt(-1)", "1 / 0", "25 |> missing", "2 <<< 2 <| 2 * 2", "", "(1 + 2"} {
		if actual, ok := calculateChatExpression(expression); ok {
			t.Errorf("%q unexpectedly evaluated to %q", expression, actual)
		}
	}
}

func TestHandleMessageRepliesToChatExpression(t *testing.T) {
	writer := &fakeWriter{}
	service := New(writer, nil)
	service.HandleMessage(message("1", "viewer", "1 + 2 * 3"))
	if len(writer.messages) != 1 || writer.messages[0] != "@viewer, 7" {
		t.Fatalf("unexpected calculator reply: %v", writer.messages)
	}
	service.HandleMessage(message("2", "another", "42"))
	if len(writer.messages) != 1 {
		t.Fatalf("a bare number should not trigger a reply: %v", writer.messages)
	}
}
