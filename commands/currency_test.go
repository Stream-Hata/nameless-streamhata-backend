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
	for _, input := range []string{"200 usd", "200 USD"} {
		actual, ok := service.convertChatCurrency(input)
		if !ok || actual != "200 USD ≈ 18000 RUB (курс ЦБ РФ)" {
			t.Fatalf("%q: got (%q, %v)", input, actual, ok)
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
	service.HandleMessage(message("1", "viewer", "200 usd"))
	if len(writer.messages) != 1 || writer.messages[0] != "@viewer, 200 USD ≈ 18000 RUB (курс ЦБ РФ)" {
		t.Fatalf("unexpected currency reply: %v", writer.messages)
	}
}
