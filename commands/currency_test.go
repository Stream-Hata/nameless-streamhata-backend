package commands

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

func TestConvertChatCurrencyToRubles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/xml")
		_, _ = writer.Write([]byte(`<ValCurs Date="01.01.2026"><Valute><CharCode>USD</CharCode><Nominal>1</Nominal><Value>90,00</Value></Valute><Valute><CharCode>EUR</CharCode><Nominal>1</Nominal><Value>100,00</Value></Valute><Valute><CharCode>XYZ</CharCode><Nominal>1</Nominal><Value>50,00</Value><Name>Редкая денежка</Name></Valute></ValCurs>`))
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
		{input: "300 бакеские", expected: "300 USD ≈ 27000 RUB (курс ЦБ РФ)"},
		{input: "300 баковичи", expected: "300 USD ≈ 27000 RUB (курс ЦБ РФ)"},
		{input: "3000 бакинских", expected: "3000 USD ≈ 270000 RUB (курс ЦБ РФ)"},
		{input: "300 евры", expected: "300 EUR ≈ 30000 RUB (курс ЦБ РФ)"},
		{input: "300 редкая денежка", expected: "300 XYZ ≈ 15000 RUB (курс ЦБ РФ)"},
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

func TestCurrencyCodeRecognizesCBRCurrencyNamesAndInflections(t *testing.T) {
	cases := map[string]string{
		"Австралийский доллар": "AUD", "Азербайджанский манат": "AZN", "Алжирских динаров": "DZD",
		"Армянских драмов": "AMD", "Батов": "THB", "Бахрейнский динар": "BHD", "Белорусский рубль": "BYN",
		"Боливиано": "BOB", "Бразильский реал": "BRL", "Вон": "KRW", "Гонконгский доллар": "HKD",
		"Гривен": "UAH", "Датская крона": "DKK", "Дирхам ОАЭ": "AED", "Доллар США": "USD", "Донгов": "VND",
		"Евры": "EUR", "Египетских фунтов": "EGP", "Злотый": "PLN", "Иен": "JPY", "Индийских рупий": "INR",
		"Иранских риалов": "IRR", "Канадский доллар": "CAD", "Катарский риал": "QAR", "Кубинских песо": "CUP",
		"Кьятов": "MMK", "Лари": "GEL", "Молдавских леев": "MDL", "Найр": "NGN", "Новозеландский доллар": "NZD",
		"Новый туркменский манат": "TMT", "Норвежских крон": "NOK", "Оманский риал": "OMR", "Румынский лей": "RON",
		"Рупий": "IDR", "Рэндов": "ZAR", "Саудовский риял": "SAR", "СДР": "XDR", "Сербских динаров": "RSD",
		"Сингапурский доллар": "SGD", "Сомов": "KGS", "Сомони": "TJS", "Так": "BDT", "Тенге": "KZT",
		"Тугриков": "MNT", "Турецких лир": "TRY", "Узбекских сумов": "UZS", "Форинтов": "HUF", "Фунт стерлингов": "GBP",
		"Чешских крон": "CZK", "Шведских крон": "SEK", "Швейцарский франк": "CHF", "Эфиопских быров": "ETB", "Юань": "CNY",
		"Бакеские": "USD", "Баковичи": "USD", "Бакинских": "USD", "Баксов": "USD",
	}
	for name, expected := range cases {
		actual, ok := currencyCode(name)
		if !ok || actual != expected {
			t.Errorf("%q: got (%q, %v), want %q", name, actual, ok, expected)
		}
	}
}

func TestCurrencyRatesDecodeWindows1251CBRResponse(t *testing.T) {
	body, err := charmap.Windows1251.NewEncoder().Bytes([]byte(`<?xml version="1.0" encoding="windows-1251"?><ValCurs><Valute><CharCode>USD</CharCode><Nominal>1</Nominal><Name>Доллар США</Name><Value>90,00</Value></Valute></ValCurs>`))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/xml; charset=windows-1251")
		_, _ = writer.Write(body)
	}))
	defer server.Close()

	service := New(nil, nil)
	service.currencyRates.endpoint = server.URL
	service.currencyRates.client = server.Client()
	actual, ok := service.convertChatCurrency("3000 бакинских")
	if !ok || actual != "3000 USD ≈ 270000 RUB (курс ЦБ РФ)" {
		t.Fatalf("got (%q, %v)", actual, ok)
	}
}
