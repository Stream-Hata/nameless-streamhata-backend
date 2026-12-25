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
)

const cbrDailyRatesURL = "https://www.cbr.ru/scripts/XML_daily.asp"

var currencyMessagePattern = regexp.MustCompile(`(?i)^\s*([0-9]+(?:[.,][0-9]+)?)\s*([a-z]{3})\s*$`)

type cbrDailyRates struct {
	Currencies []struct {
		Code    string `xml:"CharCode"`
		Nominal int    `xml:"Nominal"`
		Value   string `xml:"Value"`
	} `xml:"Valute"`
}

type currencyRates struct {
	mu       sync.Mutex
	client   *http.Client
	endpoint string
	rates    map[string]float64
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
	code := strings.ToUpper(match[2])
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
	if err := xml.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	values := map[string]float64{"RUB": 1}
	for _, currency := range payload.Currencies {
		if currency.Code == "" || currency.Nominal <= 0 {
			continue
		}
		value, err := strconv.ParseFloat(strings.ReplaceAll(currency.Value, ",", "."), 64)
		if err != nil || value <= 0 || math.IsInf(value, 0) || math.IsNaN(value) {
			continue
		}
		values[strings.ToUpper(currency.Code)] = value / float64(currency.Nominal)
	}
	if len(values) == 1 {
		return nil, fmt.Errorf("currency source did not return rates")
	}
	rates.rates = values
	rates.loadedAt = time.Now()
	return rates.rates, nil
}

func formatMoney(value float64) string {
	if value == math.Trunc(value) {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', 2, 64)
}
