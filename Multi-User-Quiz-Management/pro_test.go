package main

import (
	"encoding/json"
	"os"
	"testing"
)

func TestRegisterAndLogin(t *testing.T) {
	// 1. Setup temporary DB path for testing
	originalPath := UserDBPath
	UserDBPath = "test_users.json"
	defer func() {
		UserDBPath = originalPath
		os.Remove("test_users.json")
	}()

	// 2. Mock registration storage logic
	users := []UserAccount{
		{Username: "testuser", Password: "hashedpassword"},
	}
	saveUsers(users)

	loaded, _ := loadUsers()
	if len(loaded) != 1 || loaded[0].Username != "testuser" {
		t.Errorf("Registration storage failed")
	}
}

func TestJSONMarshalUnmarshal(t *testing.T) {
	// 1. Setup sample data
	original := []UserSession{
		{Name: "TestUser1", Score: 50},
		{Name: "TestUser2", Score: 80},
	}

	// 2. Test Marshal (Convert to JSON)
	jsonData, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Failed to marshal: %v", err)
	}

	// 3. Test Unmarshal (Convert back to struct)
	var loaded []UserSession
	err = json.Unmarshal(jsonData, &loaded)
	if err != nil {
		t.Fatalf("Failed to unmarshal: %v", err)
	}

	// 4. Verify data integrity
	if len(loaded) != len(original) {
		t.Errorf("Expected length %d, got %d", len(original), len(loaded))
	}
}
