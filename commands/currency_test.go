package commands

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConvertChatCurrencyToRubles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/xml")
		_, _ = writer.Write([]byte(`<ValCurs Date="01.01.2026"><Valute><CharCode>USD</CharCode><Nominal>1</Nominal><Value>90,00</Value></Valute><Valute><CharCode>EUR</CharCode><Nominal>1</Nominal><Value>100,00</Value></Valute></ValCurs>`))
	}))
	defer server.Close()

	service := New(nil, nil)
	service.currencyRates.endpoint = server.URL
	service.currencyRates.client = server.Client()
	for _, test := range []struct{ input, expected string }{
		{input: "200 usd", expected: "200 USD ≈ 18000 RUB (курс ЦБ РФ)"},
		{input: "200 USD", expected: "200 USD ≈ 18000 RUB (курс ЦБ РФ)"},
		{input: "300 баксов", expected: "300 USD ≈ 27000 RUB (курс ЦБ РФ)"},
		{input: "300 долларов", expected: "300 USD ≈ 27000 RUB (курс ЦБ РФ)"},
	} {
		actual, ok := service.convertChatCurrency(test.input)
		if !ok || actual != test.expected {
			t.Fatalf("%q: got (%q, %v), want %q", test.input, actual, ok, test.expected)
		}
	}
}

func TestHandleMessageRepliesToCurrencyAmount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`<ValCurs><Valute><CharCode>USD</CharCode><Nominal>1</Nominal><Value>90,00</Value></Valute></ValCurs>`))
	}))
	defer server.Close()

	writer := &fakeWriter{}
	service := New(writer, nil)
	service.currencyRates.endpoint = server.URL
	service.currencyRates.client = server.Client()
	service.HandleMessage(message("1", "viewer", "300 баксов"))
	if len(writer.messages) != 1 || writer.messages[0] != "@viewer, 300 USD ≈ 27000 RUB (курс ЦБ РФ)" {
		t.Fatalf("unexpected currency reply: %v", writer.messages)
	}
}
