package character

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/hytale-tools/blockymodel-merger/pkg/registry"
)

// Load reads a character data JSON file
func Load(path string) (*CharacterData, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read character file %s: %w", path, err)
	}

	var char CharacterData
	if err := json.Unmarshal(data, &char); err != nil {
		return nil, fmt.Errorf("failed to parse character JSON: %w", err)
	}

	return &char, nil
}

// ParseAccessorySpec parses an accessory string like "Scavenger_Hair.PitchBlack" or "AcornEarrings.Acorn.Both"
func ParseAccessorySpec(spec string) AccessorySpec {
	parts := strings.Split(spec, ".")
	result := AccessorySpec{ID: parts[0]}
	if len(parts) > 1 {
		result.Color = parts[1]
	}
	if len(parts) > 2 {
		result.Variant = parts[2]
	}
	return result
}

// AccessoryPath represents a resolved accessory with its file path
type AccessoryPath struct {
	Type            string                    // e.g., "haircut", "ears"
	Spec            AccessorySpec
	Path            string                    // resolved file path
	Entry           *registry.AccessoryEntry  // registry entry (for texture info)
	ResolvedTexture *registry.ResolvedTexture // resolved texture info
}

// Key returns a tracking identifier unique across accessory types.
// Accessory IDs alone can collide (e.g. eyebrows "Medium" vs facialHair "Medium").
func (a AccessoryPath) Key() string { return a.Type + ":" + a.Spec.ID }

// ResolveResult contains resolved accessories and any warnings
type ResolveResult struct {
	Accessories []AccessoryPath
	Warnings    []string
}

// ResolveAccessories returns all accessory paths for a character using the registry
func (c *CharacterData) ResolveAccessories(reg *registry.Registry) (*ResolveResult, error) {
	result := &ResolveResult{}
	skinTone := c.GetSkinTone()
	hidden := c.hiddenSlots(reg)

	// Helper to add an accessory if it's set
	addAccessory := func(accessoryType string, value *string) {
		if value == nil || *value == "" || hidden[accessoryType] {
			return
		}

		spec, _ := canonicalSpec(reg, accessoryType, ParseAccessorySpec(*value))

		// Look up in registry with variant support
		path, err := reg.LookupWithVariant(accessoryType, spec.ID, spec.Variant)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: %v", accessoryType, err))
			return
		}

		// Check if file exists
		if _, err := os.Stat(path); err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: file not found: %s", accessoryType, path))
			return
		}

		// Get full entry for texture info
		entry, _ := reg.GetEntry(accessoryType, spec.ID)

		// For skin-related accessories, use skin tone as color if no color specified
		colorForTexture := spec.Color
		if colorForTexture == "" && entry != nil && entry.GradientSet == "Skin" && skinTone != "" {
			colorForTexture = skinTone
		}

		// Resolve texture (greyscale or direct)
		resolvedTex, texErr := reg.ResolveTexture(accessoryType, spec.ID, colorForTexture, spec.Variant)
		if texErr != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: texture: %v", accessoryType, texErr))
		}

		// Store the color we used (for tinting later)
		spec.Color = colorForTexture

		result.Accessories = append(result.Accessories, AccessoryPath{
			Type:            accessoryType,
			Spec:            spec,
			Path:            path,
			Entry:           entry,
			ResolvedTexture: resolvedTex,
		})
	}

	// Add all accessories in a sensible order (body parts first, then clothing)
	// Body parts
	addAccessory("face", c.Face)
	addAccessory("ears", c.Ears)
	addAccessory("eyes", c.Eyes)
	addAccessory("eyebrows", c.Eyebrows)
	addAccessory("mouth", c.Mouth)
	addAccessory("facialHair", c.FacialHair)
	
	// Check headAccessory type before adding haircut
	headAccessoryEntry := (*registry.AccessoryEntry)(nil)
	if c.HeadAccessory != nil && *c.HeadAccessory != "" {
		spec, _ := canonicalSpec(reg, "headAccessory", ParseAccessorySpec(*c.HeadAccessory))
		entry, _ := reg.GetEntry("headAccessory", spec.ID)
		headAccessoryEntry = entry
	}
	
	// Handle haircut based on headAccessory type
	// FullyCovering: skip haircut (it's hidden under the head accessory)
	if !hidden["haircut"] && (headAccessoryEntry == nil || headAccessoryEntry.HeadAccessoryType != "FullyCovering") {
		if headAccessoryEntry != nil && headAccessoryEntry.HeadAccessoryType == "HalfCovering" && c.Haircut != nil && *c.Haircut != "" {
			// HalfCovering: check if haircut requires generic
			haircutSpec, _ := canonicalSpec(reg, "haircut", ParseAccessorySpec(*c.Haircut))
			haircutEntry, _ := reg.GetEntry("haircut", haircutSpec.ID)
			if haircutEntry != nil && haircutEntry.RequiresGenericHaircut && haircutEntry.HairType != "" {
				// Use generic haircut instead
				genericID := "Generic" + haircutEntry.HairType
				genericSpec := AccessorySpec{
					ID:      genericID,
					Color:   haircutSpec.Color,
					Variant: haircutSpec.Variant,
				}
				// Try to resolve generic haircut
				path, err := reg.LookupWithVariant("haircut", genericID, genericSpec.Variant)
				if err == nil {
					if _, err := os.Stat(path); err == nil {
						entry, _ := reg.GetEntry("haircut", genericID)
						colorForTexture := genericSpec.Color
						if colorForTexture == "" && entry != nil && entry.GradientSet == "Skin" && skinTone != "" {
							colorForTexture = skinTone
						}
						resolvedTex, _ := reg.ResolveTexture("haircut", genericID, colorForTexture, genericSpec.Variant)
						genericSpec.Color = colorForTexture
						result.Accessories = append(result.Accessories, AccessoryPath{
							Type:            "haircut",
							Spec:            genericSpec,
							Path:            path,
							Entry:           entry,
							ResolvedTexture: resolvedTex,
						})
					}
				}
			} else {
				// Use normal haircut
				addAccessory("haircut", c.Haircut)
			}
		} else {
			// Normal case: add haircut as usual
			addAccessory("haircut", c.Haircut)
		}
	}

	// Clothing (bottom to top layering)
	addAccessory("underwear", c.Underwear)
	addAccessory("pants", c.Pants)
	addAccessory("overpants", c.Overpants)
	addAccessory("undertop", c.Undertop)
	addAccessory("overtop", c.Overtop)
	addAccessory("shoes", c.Shoes)
	addAccessory("gloves", c.Gloves)
	addAccessory("cape", c.Cape)

	// Accessories
	addAccessory("headAccessory", c.HeadAccessory)
	addAccessory("faceAccessory", c.FaceAccessory)
	addAccessory("earAccessory", c.EarAccessory)

	return result, nil
}

// hiddenSlots returns the accessory types the worn head and face accessories
// hide, from their HidesSkinProperties (e.g. a hood hiding "Ears" and
// "EarAccessory"). Slot names map to accessory types by lowercasing the first
// letter. A face accessory hidden by the head accessory hides nothing itself,
// and neither does an accessory whose model file is missing.
func (c *CharacterData) hiddenSlots(reg *registry.Registry) map[string]bool {
	hidden := map[string]bool{}
	hideFrom := func(accessoryType string, value *string) {
		if value == nil || *value == "" || hidden[accessoryType] {
			return
		}
		spec, _ := canonicalSpec(reg, accessoryType, ParseAccessorySpec(*value))
		// Only an accessory that will actually be drawn may hide parts: one
		// whose model is missing must not leave the character without them.
		path, err := reg.LookupWithVariant(accessoryType, spec.ID, spec.Variant)
		if err != nil {
			return
		}
		if _, err := os.Stat(path); err != nil {
			return
		}
		entry, err := reg.GetEntry(accessoryType, spec.ID)
		if err != nil || entry == nil {
			return
		}
		for _, slot := range entry.HidesSkinProperties {
			if slot != "" {
				hidden[strings.ToLower(slot[:1])+slot[1:]] = true
			}
		}
	}
	hideFrom("headAccessory", c.HeadAccessory)
	hideFrom("faceAccessory", c.FaceAccessory)
	return hidden
}
