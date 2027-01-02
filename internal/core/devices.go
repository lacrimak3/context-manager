package core

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	HostDeviceID      = "host"
	devicesConfigPath = "devices.json"
)

var DefaultSkillTargetKeys = []string{"agents", "claude", "gemini"}

type SkillTargetOverride struct {
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

type DeviceSkillsConfig struct {
	Selected []string                       `json:"selected"`
	Targets  map[string]SkillTargetOverride `json:"targets,omitempty"`
}

type DeviceConfig struct {
	Name         string             `json:"name,omitempty"`
	Skills       DeviceSkillsConfig `json:"skills"`
	LastSyncedAt string             `json:"last_synced_at,omitempty"`
}

type DevicesFile struct {
	Devices map[string]DeviceConfig `json:"devices"`
}

func defaultHostDeviceName() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return HostDeviceID
	}
	return strings.TrimSpace(name)
}

func uniqueSortedStrings(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}

func NormalizeDeviceSkillsConfig(cfg DeviceSkillsConfig) DeviceSkillsConfig {
	selected := uniqueSortedStrings(cfg.Selected)
	selectedSet := make(map[string]bool, len(selected))
	for _, id := range selected {
		selectedSet[id] = true
	}
	targets := map[string]SkillTargetOverride{}
	for rawKey, ov := range cfg.Targets {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		inc := []string{}
		for _, id := range uniqueSortedStrings(ov.Include) {
			if !selectedSet[id] {
				inc = append(inc, id)
			}
		}
		exc := []string{}
		for _, id := range uniqueSortedStrings(ov.Exclude) {
			if selectedSet[id] {
				exc = append(exc, id)
			}
		}
		if len(inc) == 0 && len(exc) == 0 {
			continue
		}
		targets[key] = SkillTargetOverride{
			Include: inc,
			Exclude: exc,
		}
	}
	return DeviceSkillsConfig{
		Selected: selected,
		Targets:  targets,
	}
}

func EffectiveTargetSkills(cfg DeviceSkillsConfig, targetKey string) []string {
	set := make(map[string]bool, len(cfg.Selected))
	for _, id := range cfg.Selected {
		set[id] = true
	}
	if ov, ok := cfg.Targets[targetKey]; ok {
		for _, id := range ov.Include {
			set[id] = true
		}
		for _, id := range ov.Exclude {
			delete(set, id)
		}
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func IsSkillActiveOnDevice(cfg DeviceSkillsConfig, skillID string) bool {
	keys := append([]string{}, DefaultSkillTargetKeys...)
	for k := range cfg.Targets {
		keys = appendUnique(keys, k)
	}
	for _, k := range keys {
		if contains(EffectiveTargetSkills(cfg, k), skillID) {
			return true
		}
	}
	return false
}

func ApplySkillToggle(cfg DeviceSkillsConfig, skillIDs []string, targetKey string, on bool) DeviceSkillsConfig {
	norm := NormalizeDeviceSkillsConfig(cfg)
	if norm.Targets == nil {
		norm.Targets = map[string]SkillTargetOverride{}
	}
	targetKey = strings.TrimSpace(targetKey)
	if targetKey == "" {
		selectedSet := make(map[string]bool, len(norm.Selected))
		for _, id := range norm.Selected {
			selectedSet[id] = true
		}
		for _, id := range skillIDs {
			if on {
				selectedSet[id] = true
			} else {
				delete(selectedSet, id)
			}
			for tk, ov := range norm.Targets {
				ov.Include = removeString(ov.Include, id)
				ov.Exclude = removeString(ov.Exclude, id)
				norm.Targets[tk] = ov
			}
		}
		selected := make([]string, 0, len(selectedSet))
		for id := range selectedSet {
			selected = append(selected, id)
		}
		norm.Selected = selected
		return NormalizeDeviceSkillsConfig(norm)
	}

	selectedSet := make(map[string]bool, len(norm.Selected))
	for _, id := range norm.Selected {
		selectedSet[id] = true
	}
	ov := norm.Targets[targetKey]
	for _, id := range skillIDs {
		if on {
			ov.Exclude = removeString(ov.Exclude, id)
			if !selectedSet[id] {
				ov.Include = appendUnique(ov.Include, id)
			}
		} else {
			ov.Include = removeString(ov.Include, id)
			if selectedSet[id] {
				ov.Exclude = appendUnique(ov.Exclude, id)
			}
		}
	}
	norm.Targets[targetKey] = ov
	return NormalizeDeviceSkillsConfig(norm)
}

func removeString(items []string, target string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item != target {
			out = append(out, item)
		}
	}
	return out
}

func (h Home) readDevicesRaw() (*DevicesFile, bool, error) {
	raw, err := os.ReadFile(h.path(devicesConfigPath))
	if os.IsNotExist(err) {
		return &DevicesFile{Devices: map[string]DeviceConfig{}}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	df := &DevicesFile{Devices: map[string]DeviceConfig{}}
	if err := json.Unmarshal(raw, df); err != nil {
		return nil, true, errf("기기 설정을 읽을 수 없습니다: %v", err)
	}
	if df.Devices == nil {
		df.Devices = map[string]DeviceConfig{}
	}
	for id, dev := range df.Devices {
		dev.Skills = NormalizeDeviceSkillsConfig(dev.Skills)
		df.Devices[id] = dev
	}
	return df, true, nil
}

func (h Home) saveDevicesLocked(df *DevicesFile) error {
	if df.Devices == nil {
		df.Devices = map[string]DeviceConfig{}
	}
	for id, dev := range df.Devices {
		dev.Skills = NormalizeDeviceSkillsConfig(dev.Skills)
		df.Devices[id] = dev
	}
	raw, err := json.MarshalIndent(df, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(h.path(devicesConfigPath), string(raw)+"\n"); err != nil {
		return err
	}
	return h.commit("기기 설정 변경", devicesConfigPath)
}

func (h Home) loadDevicesMigratedLocked() (*DevicesFile, error) {
	df, exists, err := h.readDevicesRaw()
	if err != nil {
		return nil, err
	}
	if exists {
		return df, nil
	}
	legacy, err := h.skillConfig()
	if err != nil {
		return nil, err
	}
	if len(legacy.Enabled) > 0 {
		sources, serr := h.CatalogSkills()
		if serr != nil {
			return nil, serr
		}
		valid := map[string]bool{}
		for _, src := range sources {
			for _, sk := range src.Skills {
				if sk.Problem == "" {
					valid[sk.ID] = true
				}
			}
		}
		kept := make([]string, 0, len(legacy.Enabled))
		for _, id := range legacy.Enabled {
			if valid[id] {
				kept = append(kept, id)
			}
		}
		df.Devices[HostDeviceID] = DeviceConfig{
			Name: defaultHostDeviceName(),
			Skills: NormalizeDeviceSkillsConfig(DeviceSkillsConfig{
				Selected: kept,
				Targets:  map[string]SkillTargetOverride{},
			}),
		}
		if err := h.saveDevicesLocked(df); err != nil {
			return nil, err
		}
	}
	return df, nil
}

func (h Home) Devices() (*DevicesFile, error) {
	df, exists, err := h.readDevicesRaw()
	if err != nil {
		return nil, err
	}
	if exists {
		return df, nil
	}
	legacy, err := h.skillConfig()
	if err != nil {
		return nil, err
	}
	if len(legacy.Enabled) == 0 {
		return df, nil
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	return h.loadDevicesMigratedLocked()
}

func (h Home) DeviceConfig(deviceID string) (DeviceConfig, bool, error) {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = HostDeviceID
	}
	df, err := h.Devices()
	if err != nil {
		return DeviceConfig{}, false, err
	}
	dev, ok := df.Devices[deviceID]
	if !ok {
		name := ""
		if deviceID == HostDeviceID {
			name = defaultHostDeviceName()
		}
		return DeviceConfig{
			Name:   name,
			Skills: DeviceSkillsConfig{Selected: []string{}, Targets: map[string]SkillTargetOverride{}},
		}, false, nil
	}
	if dev.Name == "" && deviceID == HostDeviceID {
		dev.Name = defaultHostDeviceName()
	}
	return dev, true, nil
}

func (h Home) ResolveSkillPatterns(patterns []string) ([]Skill, error) {
	sources, err := h.CatalogSkills()
	if err != nil {
		return nil, err
	}
	return matchSkills(sources, patterns)
}

func (h Home) ValidateDeviceSkills(cfg DeviceSkillsConfig, targetKeys []string) ([]Skill, error) {
	return h.ValidateDeviceSkillsChange(DeviceSkillsConfig{}, cfg, targetKeys)
}

func skillIDsInConfig(cfg DeviceSkillsConfig) map[string]bool {
	out := map[string]bool{}
	for _, id := range cfg.Selected {
		out[id] = true
	}
	for _, ov := range cfg.Targets {
		for _, id := range ov.Include {
			out[id] = true
		}
		for _, id := range ov.Exclude {
			out[id] = true
		}
	}
	return out
}

func (h Home) ValidateDeviceSkillsChange(prev, cfg DeviceSkillsConfig, targetKeys []string) ([]Skill, error) {
	sources, err := h.CatalogSkills()
	if err != nil {
		return nil, err
	}
	byID := map[string]Skill{}
	for _, src := range sources {
		for _, sk := range src.Skills {
			byID[sk.ID] = sk
		}
	}
	prevIDs := skillIDsInConfig(prev)
	norm := NormalizeDeviceSkillsConfig(cfg)
	referenced := map[string]Skill{}
	checkID := func(id string) error {
		sk, ok := byID[id]
		if !ok {
			if prevIDs[id] {
				return nil
			}
			return errf("%w: 스킬을 찾을 수 없습니다: %s", ErrNotFound, id)
		}
		referenced[id] = sk
		return nil
	}
	for _, id := range norm.Selected {
		if err := checkID(id); err != nil {
			return nil, err
		}
	}
	for _, ov := range norm.Targets {
		for _, id := range ov.Include {
			if err := checkID(id); err != nil {
				return nil, err
			}
		}
		for _, id := range ov.Exclude {
			if err := checkID(id); err != nil {
				return nil, err
			}
		}
	}
	keysToCheck := append([]string{}, targetKeys...)
	if len(keysToCheck) == 0 {
		keysToCheck = append(keysToCheck, DefaultSkillTargetKeys...)
	}
	for k := range norm.Targets {
		keysToCheck = appendUnique(keysToCheck, k)
	}
	sort.Strings(keysToCheck)
	for _, key := range keysToCheck {
		eff := EffectiveTargetSkills(norm, key)
		prevEff := map[string]bool{}
		for _, pid := range EffectiveTargetSkills(prev, key) {
			prevEff[pid] = true
		}
		seenNames := map[string]string{}
		for _, id := range eff {
			sk, ok := byID[id]
			if !ok {
				continue
			}
			if sk.Problem != "" && !prevEff[id] {
				return nil, errf("%s: %s", sk.ID, sk.Problem)
			}
			if other, dup := seenNames[sk.Name]; dup && other != sk.ID {
				return nil, errf("%w: 같은 위치(%s)에 같은 이름의 스킬이 둘 켜져 있습니다: %s (%s, %s)", ErrSkillConflict, key, sk.Name, other, sk.ID)
			}
			seenNames[sk.Name] = sk.ID
		}
	}
	out := make([]Skill, 0, len(referenced))
	for _, sk := range referenced {
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (h Home) SaveDeviceSkills(deviceID, deviceName string, cfg DeviceSkillsConfig, targetKeys []string) (DeviceConfig, error) {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = HostDeviceID
	}
	unlock, err := h.Lock()
	if err != nil {
		return DeviceConfig{}, err
	}
	defer unlock()
	df, err := h.loadDevicesMigratedLocked()
	if err != nil {
		return DeviceConfig{}, err
	}
	existing := df.Devices[deviceID]
	if _, err := h.ValidateDeviceSkillsChange(existing.Skills, cfg, targetKeys); err != nil {
		return DeviceConfig{}, err
	}
	name := strings.TrimSpace(deviceName)
	if name == "" {
		name = existing.Name
	}
	if name == "" && deviceID == HostDeviceID {
		name = defaultHostDeviceName()
	}
	updated := DeviceConfig{
		Name:         name,
		Skills:       NormalizeDeviceSkillsConfig(cfg),
		LastSyncedAt: existing.LastSyncedAt,
	}
	df.Devices[deviceID] = updated
	if err := h.saveDevicesLocked(df); err != nil {
		return DeviceConfig{}, err
	}
	return updated, nil
}

func (h Home) MarkDeviceSynced(deviceID string, at time.Time) error {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = HostDeviceID
	}
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	df, err := h.loadDevicesMigratedLocked()
	if err != nil {
		return err
	}
	dev := df.Devices[deviceID]
	if dev.Name == "" && deviceID == HostDeviceID {
		dev.Name = defaultHostDeviceName()
	}
	dev.Skills = NormalizeDeviceSkillsConfig(dev.Skills)
	dev.LastSyncedAt = at.Format(time.RFC3339)
	df.Devices[deviceID] = dev
	return h.saveDevicesLocked(df)
}

func ReplaceSkillIDInConfig(cfg DeviceSkillsConfig, oldID, newID string) (DeviceSkillsConfig, bool) {
	changed := false
	nextSelected := make([]string, len(cfg.Selected))
	for i, id := range cfg.Selected {
		if id == oldID {
			nextSelected[i] = newID
			changed = true
		} else {
			nextSelected[i] = id
		}
	}
	nextTargets := map[string]SkillTargetOverride{}
	for tk, ov := range cfg.Targets {
		inc := make([]string, len(ov.Include))
		for i, id := range ov.Include {
			if id == oldID {
				inc[i] = newID
				changed = true
			} else {
				inc[i] = id
			}
		}
		exc := make([]string, len(ov.Exclude))
		for i, id := range ov.Exclude {
			if id == oldID {
				exc[i] = newID
				changed = true
			} else {
				exc[i] = id
			}
		}
		nextTargets[tk] = SkillTargetOverride{Include: inc, Exclude: exc}
	}
	return NormalizeDeviceSkillsConfig(DeviceSkillsConfig{
		Selected: nextSelected,
		Targets:  nextTargets,
	}), changed
}

func (h Home) ToggleDeviceSkills(deviceID, deviceName string, patterns []string, target string, on bool) (DeviceConfig, []Skill, error) {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = HostDeviceID
	}
	if len(patterns) == 0 {
		return DeviceConfig{}, nil, errf("스킬을 지정하세요")
	}
	for _, p := range patterns {
		if strings.TrimSpace(p) == "" {
			return DeviceConfig{}, nil, errf("비어 있는 스킬 ID는 지정할 수 없습니다")
		}
	}
	unlock, err := h.Lock()
	if err != nil {
		return DeviceConfig{}, nil, err
	}
	defer unlock()
	df, err := h.loadDevicesMigratedLocked()
	if err != nil {
		return DeviceConfig{}, nil, err
	}
	existing := df.Devices[deviceID]
	existingIDs := skillIDsInConfig(existing.Skills)
	sources, err := h.CatalogSkills()
	if err != nil {
		return DeviceConfig{}, nil, err
	}
	ids := make([]string, 0, len(patterns))
	matched := make([]Skill, 0, len(patterns))
	for _, pattern := range patterns {
		skills, rerr := matchSkills(sources, []string{pattern})
		if rerr != nil {
			if !on && errors.Is(rerr, ErrNotFound) && existingIDs[pattern] {
				ids = append(ids, pattern)
				matched = append(matched, Skill{ID: pattern})
				continue
			}
			return DeviceConfig{}, nil, rerr
		}
		for _, sk := range skills {
			if on && sk.Problem != "" {
				return DeviceConfig{}, nil, errf("%s: %s", sk.ID, sk.Problem)
			}
			ids = append(ids, sk.ID)
			matched = append(matched, sk)
		}
	}
	candidate := ApplySkillToggle(existing.Skills, ids, target, on)
	if _, err := h.ValidateDeviceSkillsChange(existing.Skills, candidate, nil); err != nil {
		return DeviceConfig{}, nil, err
	}
	name := strings.TrimSpace(deviceName)
	if name == "" {
		name = existing.Name
	}
	if name == "" && deviceID == HostDeviceID {
		name = defaultHostDeviceName()
	}
	updated := DeviceConfig{
		Name:         name,
		Skills:       NormalizeDeviceSkillsConfig(candidate),
		LastSyncedAt: existing.LastSyncedAt,
	}
	df.Devices[deviceID] = updated
	if err := h.saveDevicesLocked(df); err != nil {
		return DeviceConfig{}, nil, err
	}
	return updated, matched, nil
}

func (h Home) pruneMissingFromDevicesLocked() error {
	df, exists, err := h.readDevicesRaw()
	if err != nil || !exists {
		return err
	}
	sources, err := h.CatalogSkills()
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, src := range sources {
		for _, sk := range src.Skills {
			known[sk.ID] = true
		}
	}
	changed := false
	for id, dev := range df.Devices {
		nextSelected := make([]string, 0, len(dev.Skills.Selected))
		for _, sid := range dev.Skills.Selected {
			if !known[sid] {
				changed = true
				continue
			}
			nextSelected = append(nextSelected, sid)
		}
		nextTargets := map[string]SkillTargetOverride{}
		for tk, ov := range dev.Skills.Targets {
			nextInc := make([]string, 0, len(ov.Include))
			for _, sid := range ov.Include {
				if !known[sid] {
					changed = true
					continue
				}
				nextInc = append(nextInc, sid)
			}
			nextExc := make([]string, 0, len(ov.Exclude))
			for _, sid := range ov.Exclude {
				if !known[sid] {
					changed = true
					continue
				}
				nextExc = append(nextExc, sid)
			}
			if len(nextInc) > 0 || len(nextExc) > 0 {
				nextTargets[tk] = SkillTargetOverride{Include: nextInc, Exclude: nextExc}
			}
		}
		dev.Skills = NormalizeDeviceSkillsConfig(DeviceSkillsConfig{
			Selected: nextSelected,
			Targets:  nextTargets,
		})
		df.Devices[id] = dev
	}
	if !changed {
		return nil
	}
	return h.saveDevicesLocked(df)
}

func (h Home) RemoveDevice(deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" || deviceID == HostDeviceID {
		return nil
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	df, exists, err := h.readDevicesRaw()
	if err != nil || !exists {
		return err
	}
	if _, ok := df.Devices[deviceID]; !ok {
		return nil
	}
	delete(df.Devices, deviceID)
	return h.saveDevicesLocked(df)
}

func (h Home) pruneSourceFromDevicesLocked(source string) error {
	df, exists, err := h.readDevicesRaw()
	if err != nil || !exists {
		return err
	}
	prefix := source + "/"
	changed := false
	for id, dev := range df.Devices {
		nextSelected := make([]string, 0, len(dev.Skills.Selected))
		for _, sid := range dev.Skills.Selected {
			if strings.HasPrefix(sid, prefix) {
				changed = true
				continue
			}
			nextSelected = append(nextSelected, sid)
		}
		nextTargets := map[string]SkillTargetOverride{}
		for tk, ov := range dev.Skills.Targets {
			nextInc := make([]string, 0, len(ov.Include))
			for _, sid := range ov.Include {
				if strings.HasPrefix(sid, prefix) {
					changed = true
					continue
				}
				nextInc = append(nextInc, sid)
			}
			nextExc := make([]string, 0, len(ov.Exclude))
			for _, sid := range ov.Exclude {
				if strings.HasPrefix(sid, prefix) {
					changed = true
					continue
				}
				nextExc = append(nextExc, sid)
			}
			if len(nextInc) > 0 || len(nextExc) > 0 {
				nextTargets[tk] = SkillTargetOverride{Include: nextInc, Exclude: nextExc}
			}
		}
		dev.Skills = NormalizeDeviceSkillsConfig(DeviceSkillsConfig{
			Selected: nextSelected,
			Targets:  nextTargets,
		})
		df.Devices[id] = dev
	}
	if !changed {
		return nil
	}
	return h.saveDevicesLocked(df)
}
