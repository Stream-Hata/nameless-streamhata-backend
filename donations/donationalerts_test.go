package donations

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type donationAlertsRoundTripFunc func(*http.Request) (*http.Response, error)

func (f donationAlertsRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestFetchUserRefreshesRejectedStoredAccessToken(t *testing.T) {
	provider := NewDonationAlerts(DonationAlertsConfig{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		AccessToken:  "expired-access",
		RefreshToken: "stored-refresh",
	})
	userRequests := 0
	provider.http = &http.Client{Transport: donationAlertsRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		response := func(status int, body string) *http.Response {
			return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: request}
		}
		switch request.URL.Path {
		case "/api/v1/user/oauth":
			userRequests++
			if userRequests == 1 {
				if got := request.Header.Get("Authorization"); got != "Bearer expired-access" {
					t.Fatalf("first user request used %q", got)
				}
				return response(http.StatusUnauthorized, `{"message":"Unauthenticated."}`), nil
			}
			if got := request.Header.Get("Authorization"); got != "Bearer refreshed-access" {
				t.Fatalf("retried user request used %q", got)
			}
			return response(http.StatusOK, `{"data":{"id":42,"name":"streamer","socket_connection_token":"socket-token"}}`), nil
		case "/oauth/token":
			if err := request.ParseForm(); err != nil {
				t.Fatalf("parse refresh request: %v", err)
			}
			if got := request.Form.Get("grant_type"); got != "refresh_token" {
				t.Fatalf("grant_type = %q", got)
			}
			if got := request.Form.Get("refresh_token"); got != "stored-refresh" {
				t.Fatalf("refresh_token = %q", got)
			}
			return response(http.StatusOK, `{"access_token":"refreshed-access","refresh_token":"refreshed-refresh"}`), nil
		default:
			t.Fatalf("unexpected URL %s", request.URL.String())
			return nil, nil
		}
	})}

	profile, err := provider.fetchUserWithRefresh(context.Background())
	if err != nil {
		t.Fatalf("fetchUserWithRefresh() error = %v", err)
	}
	if profile.Data.ID != 42 {
		t.Fatalf("profile ID = %d, want 42", profile.Data.ID)
	}
	if userRequests != 2 {
		t.Fatalf("user endpoint requests = %d, want 2", userRequests)
	}
	if provider.tokens.AccessToken != "refreshed-access" || provider.tokens.RefreshToken != "refreshed-refresh" {
		t.Fatal("refresh response tokens were not retained")
	}
}

func TestIsAuthorizationFailure(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		if !isAuthorizationFailure(&donationAlertsAPIError{endpoint: "user", statusCode: status}) {
			t.Errorf("status %d should trigger refresh", status)
		}
	}
	if isAuthorizationFailure(&donationAlertsAPIError{endpoint: "user", statusCode: http.StatusInternalServerError}) {
		t.Error("server error should not trigger refresh")
	}
	if isAuthorizationFailure(&url.Error{Op: "Get", URL: "test", Err: io.EOF}) {
		t.Error("transport error should not trigger refresh")
	}
}
