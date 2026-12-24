package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hytale-tools/blockymodel-merger/pkg/util"
)

const (
	defaultDataDir   = "data"
	defaultAssetsDir = "assets"
)

// TextureEntry represents a pre-colored texture option
type TextureEntry struct {
	Texture   string   `json:"Texture"`
	BaseColor []string `json:"BaseColor"`
}

// VariantEntry represents a variant option within an accessory
type VariantEntry struct {
	Model            string                  `json:"Model"`
	GreyscaleTexture string                  `json:"GreyscaleTexture"`
	Textures         map[string]TextureEntry `json:"Textures"` // For pre-colored textures
	FallbackPartId   string                  `json:"FallbackPartId,omitempty"` // Retired entry ID this variant replaces
}

// AccessoryEntry represents an entry in a registry JSON file
type AccessoryEntry struct {
	ID               string                  `json:"Id"`
	Name             string                  `json:"Name"`
	Model            string                  `json:"Model"`
	GreyscaleTexture string                  `json:"GreyscaleTexture"`
	GradientSet      string                  `json:"GradientSet"`
	IsDefaultAsset   bool                    `json:"IsDefaultAsset,omitempty"` // Entry the game uses when the slot is unset
	Variants         map[string]VariantEntry `json:"Variants"`
	Textures         map[string]TextureEntry `json:"Textures"` // For pre-colored textures at top level
	FallbackPartIds  []string                `json:"FallbackPartIds,omitempty"` // Retired entry IDs this entry replaces
	HidesSkinProperties []string             `json:"HidesSkinProperties,omitempty"` // Character slots this accessory hides when worn, e.g. "Ears", "EarAccessory"

	// HeadAccessory-specific fields
	HeadAccessoryType string `json:"HeadAccessoryType,omitempty"` // "Simple", "HalfCovering", "FullyCovering"
	
	// Haircut-specific fields
	HairType               string `json:"HairType,omitempty"`            // e.g., "Short", "Medium", "Long"
	RequiresGenericHaircut bool   `json:"RequiresGenericHaircut,omitempty"` // If true, use Generic{HairType} when HalfCovering
}

// ResolvedTexture contains the resolved texture info for an accessory
type ResolvedTexture struct {
	GreyscaleTexture string   // Path to greyscale texture (for tinting)
	GradientSet      string   // Gradient set name (for tinting)
	DirectTexture    string   // Path to pre-colored texture (no tinting needed)
	BaseColor        []string // Base colors for display
}

// Sentinel errors for embedders to classify failures with errors.Is: whether
// a lookup failed because of the caller's input or the deployment.
var (
	// ErrNotFound reports bad caller input: an unknown field type, accessory
	// ID, or a color/variant with no matching texture.
	ErrNotFound = errors.New("not found")

	// ErrRegistryUnavailable reports a registry file that was never loaded -
	// a deployment problem (data files not extracted), not the caller's.
	ErrRegistryUnavailable = errors.New("registry not available")
)

// Registry holds all accessory registries loaded from data/*.json
type Registry struct {
	entries    map[string]map[string]AccessoryEntry // registryName -> id -> entry
	defaults   map[string]string                    // registryName -> ID of first IsDefaultAsset entry (file order)
	aliases    map[string]map[string]alias          // registryName -> retired ID -> replacement
	dataDir    string                                // Base path for data directory
	assetsDir  string                                // Base path for assets directory
}

// alias is the replacement for a retired accessory ID: an entry, and for IDs
// folded into another entry as one of its variants, that variant.
type alias struct {
	id      string
	variant string
}

// Mapping from character data field names to registry file names
var fieldToRegistry = map[string]string{
	"bodyCharacteristic": "BodyCharacteristics",
	"face":          "Faces",
	"ears":          "Ears",
	"eyes":          "Eyes",
	"eyebrows":      "Eyebrows",
	"mouth":         "Mouths",
	"facialHair":    "FacialHair",
	"haircut":       "Haircuts",
	"underwear":     "Underwear",
	"pants":         "Pants",
	"overpants":     "Overpants",
	"undertop":      "Undertops",
	"overtop":       "Overtops",
	"shoes":         "Shoes",
	"gloves":        "Gloves",
	"cape":          "Capes",
	"headAccessory": "HeadAccessory",
	"faceAccessory": "FaceAccessory",
	"earAccessory":  "EarAccessory",
	"skinFeature":   "SkinFeatures",
}

// Load reads all registry files from the data directory
// If basePath is empty, uses default "data" and "assets" directories
// Optional dataDirName and assetsDirName allow custom directory names (defaults: "data", "assets")
func Load(basePath ...string) (*Registry, error) {
	var base, dataDirName, assetsDirName string
	if len(basePath) > 0 {
		base = basePath[0]
	}
	if len(basePath) > 1 {
		dataDirName = basePath[1]
	}
	if len(basePath) > 2 {
		assetsDirName = basePath[2]
	}
	
	if dataDirName == "" {
		dataDirName = defaultDataDir
	}
	if assetsDirName == "" {
		assetsDirName = defaultAssetsDir
	}
	
	dataDir := dataDirName
	assetsDir := assetsDirName
	
	if base != "" {
		dataDir = filepath.Join(base, dataDirName)
		assetsDir = filepath.Join(base, assetsDirName)
	}
	
	r := &Registry{
		entries: make(map[string]map[string]AccessoryEntry),
		defaults: make(map[string]string),
		aliases: make(map[string]map[string]alias),
		dataDir: dataDir,
		assetsDir: assetsDir,
	}

	for _, registryName := range fieldToRegistry {
		path := filepath.Join(r.dataDir, registryName+".json")
		if err := r.loadRegistry(registryName, path); err != nil {
			// Skip missing registries with a warning
			util.Logger.Warn("Could not load registry",
				"registry", registryName,
				"error", err)
			continue
		}
	}

	return r, nil
}

func (r *Registry) loadRegistry(name, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var entries []AccessoryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("failed to parse %s: %w", path, err)
	}

	r.entries[name] = make(map[string]AccessoryEntry)
	r.aliases[name] = make(map[string]alias)
	addAlias := func(old string, to alias) {
		// First claim in file order wins.
		if _, ok := r.aliases[name][old]; old != "" && !ok {
			r.aliases[name][old] = to
		}
	}
	for _, entry := range entries {
		if entry.ID != "" {
			r.entries[name][entry.ID] = entry
			// First flagged entry in file order wins (Faces flags two).
			if entry.IsDefaultAsset {
				if _, ok := r.defaults[name]; !ok {
					r.defaults[name] = entry.ID
				}
			}
			for _, old := range entry.FallbackPartIds {
				addAlias(old, alias{id: entry.ID})
			}
			// Sorted so a retired ID claimed by two variants resolves the
			// same way every run.
			variantNames := make([]string, 0, len(entry.Variants))
			for v := range entry.Variants {
				variantNames = append(variantNames, v)
			}
			sort.Strings(variantNames)
			for _, v := range variantNames {
				addAlias(entry.Variants[v].FallbackPartId, alias{id: entry.ID, variant: v})
			}
		}
	}

	return nil
}

// DefaultFor returns the accessory ID flagged IsDefaultAsset for the given
// character field (e.g. "eyes" -> "Medium_Eyes"). When several entries are
// flagged, the first in file order wins. ok is false when the field is
// unknown, its registry was not loaded, or no entry is flagged.
func (r *Registry) DefaultFor(fieldType string) (string, bool) {
	registryName, ok := fieldToRegistry[fieldType]
	if !ok {
		return "", false
	}
	id, ok := r.defaults[registryName]
	return id, ok
}

// Canonical maps a retired accessory ID to its replacement. The game renamed
// and merged cosmetics over time, recording each retired ID on its successor:
// an entry's FallbackPartIds (Mouth_Makeup -> Mouth_PronouncedLips), or a
// variant's FallbackPartId when the old entry became a variant of another
// (FloppyBunnyJersey -> Sweater's Bunny variant). Saved characters still carry
// the old IDs. A replacement variant overrides the given one, which belonged
// to the retired entry. IDs that are live entries, or unknown, come back
// unchanged with migrated false.
func (r *Registry) Canonical(fieldType, id, variant string) (newID, newVariant string, migrated bool) {
	registryName, ok := fieldToRegistry[fieldType]
	if !ok {
		return id, variant, false
	}
	if _, live := r.entries[registryName][id]; live {
		return id, variant, false
	}
	a, ok := r.aliases[registryName][id]
	if !ok {
		return id, variant, false
	}
	if a.variant != "" {
		variant = a.variant
	}
	return a.id, variant, true
}

// LookupWithVariant finds an accessory by field type, ID, and optional variant
func (r *Registry) LookupWithVariant(fieldType, id, variant string) (string, error) {
	registryName, ok := fieldToRegistry[fieldType]
	if !ok {
		return "", fmt.Errorf("unknown field type %s: %w", fieldType, ErrNotFound)
	}

	registry, ok := r.entries[registryName]
	if !ok {
		return "", fmt.Errorf("registry not loaded: %s: %w", registryName, ErrRegistryUnavailable)
	}

	entry, ok := registry[id]
	if !ok {
		return "", fmt.Errorf("accessory '%s' in %s registry: %w", id, registryName, ErrNotFound)
	}

	var modelPath string

	// Check for variant first if specified
	if variant != "" && entry.Variants != nil {
		if variantEntry, ok := entry.Variants[variant]; ok {
			modelPath = variantEntry.Model
		}
	}

	// Fall back to top-level model
	if modelPath == "" {
		modelPath = entry.Model
	}

	// If still no model, try first variant as default
	if modelPath == "" && entry.Variants != nil {
		for _, v := range entry.Variants {
			if v.Model != "" {
				modelPath = v.Model
				break
			}
		}
	}

	if modelPath == "" {
		return "", fmt.Errorf("accessory '%s' has no model path (variant: %s): %w", id, variant, ErrNotFound)
	}

	// Return path relative to base directory (e.g., "{assetsDir}/Cosmetics/...")
	// Use the actual assetsDir from registry (which may be custom)
	assetsDirName := filepath.Base(r.assetsDir)
	if assetsDirName == "" {
		assetsDirName = defaultAssetsDir
	}
	return filepath.Join(assetsDirName, modelPath), nil
}

// Lookup finds an accessory by field type and ID (no variant)
func (r *Registry) Lookup(fieldType, id string) (string, error) {
	return r.LookupWithVariant(fieldType, id, "")
}

// GetEntry returns the full entry for an accessory (for texture info, etc.)
func (r *Registry) GetEntry(fieldType, id string) (*AccessoryEntry, error) {
	registryName, ok := fieldToRegistry[fieldType]
	if !ok {
		return nil, fmt.Errorf("unknown field type %s: %w", fieldType, ErrNotFound)
	}

	registry, ok := r.entries[registryName]
	if !ok {
		return nil, fmt.Errorf("registry not loaded: %s: %w", registryName, ErrRegistryUnavailable)
	}

	entry, ok := registry[id]
	if !ok {
		return nil, fmt.Errorf("accessory '%s' in %s registry: %w", id, registryName, ErrNotFound)
	}

	return &entry, nil
}

// ResolveTexture finds the texture for an accessory given color and variant
// Returns either a greyscale texture (for tinting) or a direct texture path
// Paths are returned relative to base directory (e.g., "assets/Cosmetics/...")
func (r *Registry) ResolveTexture(fieldType, id, color, variant string) (*ResolvedTexture, error) {
	entry, err := r.GetEntry(fieldType, id)
	if err != nil {
		return nil, err
	}

	result := &ResolvedTexture{
		GradientSet: entry.GradientSet,
	}

	// Get the actual assets directory name (may be custom)
	assetsDirName := filepath.Base(r.assetsDir)
	if assetsDirName == "" {
		assetsDirName = defaultAssetsDir
	}

	// First check variant-level textures if variant is specified
	if variant != "" && entry.Variants != nil {
		if variantEntry, ok := entry.Variants[variant]; ok {
			// Check for variant's Textures map (pre-colored)
			if color != "" && variantEntry.Textures != nil {
				if texEntry, ok := variantEntry.Textures[color]; ok {
					// Ensure path starts with assets directory name (JSON paths are relative to assets directory)
					texturePath := texEntry.Texture
					if !strings.HasPrefix(texturePath, assetsDirName+"/") && !strings.HasPrefix(texturePath, assetsDirName+string(filepath.Separator)) {
						texturePath = filepath.Join(assetsDirName, texturePath)
					}
					result.DirectTexture = texturePath
					result.BaseColor = texEntry.BaseColor
					return result, nil
				}
			}
			// Check for variant's greyscale texture
			if variantEntry.GreyscaleTexture != "" {
				// Ensure path starts with assets directory name (JSON paths are relative to assets directory)
				texturePath := variantEntry.GreyscaleTexture
				if !strings.HasPrefix(texturePath, assetsDirName+"/") && !strings.HasPrefix(texturePath, assetsDirName+string(filepath.Separator)) {
					texturePath = filepath.Join(assetsDirName, texturePath)
				}
				result.GreyscaleTexture = texturePath
				return result, nil
			}
		}
	}

	// Check top-level Textures map (pre-colored)
	if color != "" && entry.Textures != nil {
		if texEntry, ok := entry.Textures[color]; ok {
			// Ensure path starts with assets directory name (JSON paths are relative to assets directory)
			texturePath := texEntry.Texture

			if !strings.HasPrefix(texturePath, assetsDirName+"/") && !strings.HasPrefix(texturePath, assetsDirName+string(filepath.Separator)) {
				texturePath = filepath.Join(assetsDirName, texturePath)
			}

			result.DirectTexture = texturePath
			result.BaseColor = texEntry.BaseColor
			return result, nil
		}
	}

	// Fall back to top-level greyscale texture
	if entry.GreyscaleTexture != "" {
		// Ensure path starts with assets directory name (JSON paths are relative to assets directory)
		texturePath := entry.GreyscaleTexture
		if !strings.HasPrefix(texturePath, assetsDirName+"/") && !strings.HasPrefix(texturePath, assetsDirName+string(filepath.Separator)) {
			texturePath = filepath.Join(assetsDirName, texturePath)
		}
		result.GreyscaleTexture = texturePath
		return result, nil
	}

	return nil, fmt.Errorf("no texture found for %s (color: %s, variant: %s): %w", id, color, variant, ErrNotFound)
}
