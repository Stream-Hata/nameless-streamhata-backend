package redemptions

import (
	"encoding/json"
	"testing"
)

func TestWheelRewardUsesIDAndPrompt(t *testing.T) {
	service := New(nil, nil, nil)
	_, err := service.Upsert(Mapping{
		ID: "reward-id", RewardTitle: "Old title", Action: "wheel", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	service.SetWheelEntry(func(userID, login, name, title string, luck bool, bet int) error {
		called = true
		if userID != "viewer-id" || name != "Viewer" || title != "Test lot" || !luck || bet != 250 {
			t.Errorf("unexpected wheel entry: %q, %q, %q, luck=%v, bet=%d", userID, name, title, luck, bet)
		}
		return nil
	})
	service.HandleNotification("channel.channel_points_custom_reward_redemption.add", json.RawMessage(`{
		"id": "redemption", "user_id": "viewer-id", "user_name": "Viewer", "user_input": "Test lot",
		"reward": {"id": "reward-id", "title": "New title", "prompt": "Введите лот с УДАЧЕЙ", "cost": 250}
	}`))
	if !called {
		t.Fatal("wheel entry was not called")
	}
}
