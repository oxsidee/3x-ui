package service

import "encoding/json"

type BridgeBlockState struct {
	Address  string  `json:"address"`
	Notified []int64 `json:"notified,omitempty"`
}

func (s *SettingService) GetBridgeBlockCheckEnabled() (bool, error) {
	return s.getBool("bridgeBlockCheckEnabled")
}

func (s *SettingService) GetBridgeBlockTelegramEnabled() (bool, error) {
	return s.getBool("bridgeBlockTelegramEnabled")
}

func (s *SettingService) GetBridgeBlockCheckState() (map[int]BridgeBlockState, error) {
	raw, err := s.getString("bridgeBlockCheckState")
	if err != nil {
		return nil, err
	}
	var state map[int]BridgeBlockState
	err = json.Unmarshal([]byte(raw), &state)
	return state, err
}

func (s *SettingService) SetBridgeBlockCheckState(state map[int]BridgeBlockState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.setString("bridgeBlockCheckState", string(raw))
}
