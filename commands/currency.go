package commands

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html/charset"
)

const cbrDailyRatesURL = "https://www.cbr.ru/scripts/XML_daily.asp"

var currencyMessagePattern = regexp.MustCompile(`(?i)^\s*([0-9]+(?:[.,][0-9]+)?)\s+(.+?)\s*$`)

var currencyAliases = map[string]string{
	"бакс": "USD", "бакса": "USD", "баксов": "USD", "баксы": "USD", "баксик": "USD", "баксика": "USD", "баксиков": "USD",
	"доллар": "USD", "доллара": "USD", "долларов": "USD", "доллары": "USD", "доллар сша": "USD", "долларов сша": "USD", "американский доллар": "USD", "американских долларов": "USD",
	"канадский доллар": "CAD", "канадских долларов": "CAD", "австралийский доллар": "AUD", "австралийских долларов": "AUD", "гонконгский доллар": "HKD", "гонконгских долларов": "HKD", "сингапурский доллар": "SGD", "сингапурских долларов": "SGD",
	"евро": "EUR", "евра": "EUR",
	"фунт": "GBP", "фунта": "GBP", "фунтов": "GBP", "фунты": "GBP", "фунт стерлингов": "GBP", "фунтов стерлингов": "GBP",
	"юань": "CNY", "юаня": "CNY", "юаней": "CNY", "юани": "CNY",
	"иена": "JPY", "иены": "JPY", "иен": "JPY", "йена": "JPY", "йены": "JPY", "йен": "JPY",
	"тенге": "KZT", "гривна": "UAH", "гривны": "UAH", "гривен": "UAH", "гривну": "UAH",
	"злотый": "PLN", "злотых": "PLN", "злотые": "PLN", "лира": "TRY", "лиры": "TRY", "лир": "TRY",
	"рупия": "INR", "рупии": "INR", "рупий": "IDR", "франк": "CHF", "франка": "CHF", "франков": "CHF",
	"бакеские": "USD", "баковичи": "USD", "бакинские": "USD", "бакинских": "USD", "бакинский манат": "AZN", "бакинских манатов": "AZN", "евры": "EUR", "еврики": "EUR", "еврочки": "EUR", "зелень": "USD", "зелёные": "USD",
	"рубль": "RUB", "рубля": "RUB", "рублей": "RUB", "рубли": "RUB",
}

var currencyPrefixes = []struct{ prefix, code string }{
	{"американ", "USD"}, {"сша", "USD"}, {"канад", "CAD"}, {"австрал", "AUD"}, {"гонконг", "HKD"}, {"сингапур", "SGD"}, {"новозеланд", "NZD"},
	{"евр", "EUR"}, {"еврик", "EUR"}, {"бакс", "USD"}, {"бакес", "USD"}, {"баков", "USD"}, {"бакин", "USD"}, {"баксик", "USD"}, {"доллар", "USD"}, {"buck", "USD"}, {"dollar", "USD"}, {"greenback", "USD"}, {"зел", "USD"},
	{"англий", "GBP"}, {"британ", "GBP"}, {"фунт", "GBP"}, {"pound", "GBP"}, {"квид", "GBP"}, {"quid", "GBP"}, {"юан", "CNY"}, {"китайск", "CNY"}, {"yuan", "CNY"}, {"rmb", "CNY"},
	{"япон", "JPY"}, {"иен", "JPY"}, {"йен", "JPY"}, {"yen", "JPY"}, {"австралий", "AUD"}, {"канад", "CAD"}, {"гонконг", "HKD"}, {"сингапур", "SGD"}, {"новозеланд", "NZD"},
	{"азербайджан", "AZN"}, {"алжир", "DZD"}, {"армян", "AMD"}, {"тайск", "THB"}, {"бат", "THB"}, {"бахрейн", "BHD"}, {"белорус", "BYN"}, {"болив", "BOB"}, {"бразиль", "BRL"}, {"корей", "KRW"},
	{"украин", "UAH"}, {"грив", "UAH"}, {"датск", "DKK"}, {"дирхам", "AED"}, {"оаэ", "AED"}, {"вьетнам", "VND"}, {"донг", "VND"}, {"египет", "EGP"}, {"злот", "PLN"},
	{"индий", "INR"}, {"иран", "IRR"}, {"катар", "QAR"}, {"кубин", "CUP"}, {"кьят", "MMK"}, {"лари", "GEL"}, {"молдав", "MDL"}, {"найр", "NGN"}, {"туркмен", "TMT"},
	{"норвеж", "NOK"}, {"оман", "OMR"}, {"румын", "RON"}, {"индонез", "IDR"}, {"ранд", "ZAR"}, {"рэнд", "ZAR"}, {"сауд", "SAR"}, {"сдр", "XDR"}, {"серб", "RSD"},
	{"киргиз", "KGS"}, {"сомони", "TJS"}, {"сом", "KGS"}, {"таджик", "TJS"}, {"сомони", "TJS"}, {"бангладеш", "BDT"}, {"так", "BDT"}, {"казах", "KZT"}, {"тенге", "KZT"}, {"монгол", "MNT"}, {"тугрик", "MNT"},
	{"турец", "TRY"}, {"лир", "TRY"}, {"узбек", "UZS"}, {"сум", "UZS"}, {"венгр", "HUF"}, {"форинт", "HUF"}, {"чеш", "CZK"}, {"швед", "SEK"}, {"швейцар", "CHF"}, {"франк", "CHF"},
	{"эфиоп", "ETB"}, {"быр", "ETB"}, {"реал", "BRL"}, {"вон", "KRW"}, {"песо", "CUP"}, {"динар", "DZD"}, {"риал", "IRR"}, {"крон", "CZK"}, {"крона", "CZK"}, {"манат", "AZN"}, {"лей", "RON"}, {"руб", "RUB"},
}

func normalizeCurrencyName(value string) string {
	return strings.Trim(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "ё", "е"), ".,!?;:")
}

func currencyCode(value string) (string, bool) {
	name := normalizeCurrencyName(value)
	if code, exists := currencyAliases[name]; exists {
		return code, true
	}
	code := strings.ToUpper(name)
	if len(code) == 3 {
		valid := true
		for _, char := range code {
			if char < 'A' || char > 'Z' {
				valid = false
				break
			}
		}
		if valid {
			return code, true
		}
	}
	for _, word := range strings.Fields(name) {
		for _, currency := range currencyPrefixes {
			if strings.HasPrefix(word, currency.prefix) {
				return currency.code, true
			}
		}
	}
	return "", false
}

type cbrDailyRates struct {
	Currencies []struct {
		Code    string `xml:"CharCode"`
		Nominal int    `xml:"Nominal"`
		Value   string `xml:"Value"`
		Name    string `xml:"Name"`
	} `xml:"Valute"`
}

type currencyRates struct {
	mu       sync.Mutex
	client   *http.Client
	endpoint string
	rates    map[string]float64
	names    map[string]string
	loadedAt time.Time
}

func newCurrencyRates() *currencyRates {
	return &currencyRates{
		client:   &http.Client{Timeout: 4 * time.Second},
		endpoint: cbrDailyRatesURL,
	}
}

func (s *Service) convertChatCurrency(text string) (string, bool) {
	match := currencyMessagePattern.FindStringSubmatch(text)
	if len(match) != 3 || s.currencyRates == nil {
		return "", false
	}
	amount, err := strconv.ParseFloat(strings.ReplaceAll(match[1], ",", "."), 64)
	if err != nil || math.IsInf(amount, 0) || math.IsNaN(amount) {
		return "", false
	}
	code, ok := currencyCode(match[2])
	if !ok {
		var err error
		code, err = s.currencyRates.codeForName(match[2])
		if err != nil {
			return "", false
		}
	}
	converted, err := s.currencyRates.toRubles(amount, code)
	if err != nil {
		return "", false
	}
	return fmt.Sprintf("%s %s ≈ %s RUB (курс ЦБ РФ)", formatMoney(amount), code, formatMoney(converted)), true
}

func (rates *currencyRates) toRubles(amount float64, code string) (float64, error) {
	if code == "RUB" {
		return amount, nil
	}
	values, err := rates.get()
	if err != nil {
		return 0, err
	}
	perUnit, exists := values[code]
	if !exists {
		return 0, fmt.Errorf("unknown currency %q", code)
	}
	return amount * perUnit, nil
}

func (rates *currencyRates) get() (map[string]float64, error) {
	rates.mu.Lock()
	defer rates.mu.Unlock()
	if len(rates.rates) > 0 && time.Since(rates.loadedAt) < 12*time.Hour {
		return rates.rates, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rates.endpoint, nil)
	if err != nil {
		return nil, err
	}
	response, err := rates.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("currency source returned HTTP %d", response.StatusCode)
	}

	var payload cbrDailyRates
	decoder := xml.NewDecoder(io.LimitReader(response.Body, 1<<20))
	decoder.CharsetReader = charset.NewReaderLabel
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	values := map[string]float64{"RUB": 1}
	names := make(map[string]string, len(payload.Currencies))
	for _, currency := range payload.Currencies {
		if currency.Code == "" || currency.Nominal <= 0 {
			continue
		}
		value, err := strconv.ParseFloat(strings.ReplaceAll(currency.Value, ",", "."), 64)
		if err != nil || value <= 0 || math.IsInf(value, 0) || math.IsNaN(value) {
			continue
		}
		code := strings.ToUpper(currency.Code)
		values[code] = value / float64(currency.Nominal)
		if name := normalizeCurrencyName(currency.Name); name != "" {
			names[name] = code
		}
	}
	if len(values) == 1 {
		return nil, fmt.Errorf("currency source did not return rates")
	}
	rates.rates = values
	rates.names = names
	rates.loadedAt = time.Now()
	return rates.rates, nil
}

func (rates *currencyRates) codeForName(name string) (string, error) {
	if _, err := rates.get(); err != nil {
		return "", err
	}
	rates.mu.Lock()
	defer rates.mu.Unlock()
	code, ok := rates.names[normalizeCurrencyName(name)]
	if !ok {
		return "", fmt.Errorf("unknown currency name %q", name)
	}
	return code, nil
}

func formatMoney(value float64) string {
	if value == math.Trunc(value) {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', 2, 64)
}
