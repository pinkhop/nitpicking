package core

import (
	"crypto/sha3"
	"encoding/binary"
	"fmt"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

var authorAdjectives = [256]string{
	"able", "active", "adept", "agile", "airy", "alert", "alpine", "amber",
	"ample", "apt", "arctic", "ardent", "astute", "azure", "balmy", "beaming",
	"blithe", "bold", "bouncy", "brave", "breezy", "bright", "brilliant", "brisk",
	"broad", "bronze", "buoyant", "calm", "candid", "canny", "capable", "careful",
	"cheery", "chipper", "civic", "classic", "clean", "clear", "clever", "coastal",
	"cobalt", "compact", "crisp", "dainty", "dapper", "daring", "dashing", "decent",
	"deep", "deft", "deluxe", "direct", "distinct", "driven", "durable", "eager",
	"early", "earnest", "earthy", "easy", "ebony", "electric", "elegant", "emerald",
	"epic", "exact", "expert", "fair", "faithful", "fast", "fearless", "feisty",
	"festive", "fierce", "fine", "firm", "fleet", "floral", "fluent", "focused",
	"fresh", "gallant", "gentle", "genuine", "gifted", "gilded", "glad", "gleaming",
	"glossy", "glowing", "golden", "graceful", "grand", "hale", "handy", "happy",
	"hardy", "harmonic", "healthy", "hearty", "helpful", "heroic", "honest", "icy",
	"ideal", "indigo", "inland", "inspired", "intact", "intrepid", "ivory", "jade",
	"jaunty", "jazzy", "jolly", "jovial", "joyful", "jubilant", "just", "keen",
	"kind", "kindly", "kinetic", "knowing", "lasting", "lavish", "leading", "lean",
	"level", "light", "limber", "lithe", "lively", "lofty", "loyal", "lucid",
	"lucky", "lunar", "lush", "magnetic", "majestic", "mellow", "merry", "mighty",
	"mild", "mindful", "minty", "modern", "modest", "mystic", "neat", "nimble",
	"noble", "nordic", "northern", "notable", "novel", "oaken", "olive", "open",
	"optimal", "opulent", "orange", "orderly", "ornate", "pacific", "patient", "peaceful",
	"pearly", "peppy", "perky", "placid", "playful", "pleasant", "plucky", "poised",
	"polished", "polite", "proud", "quaint", "quick", "quiet", "radiant", "rapid",
	"rare", "ready", "real", "refined", "regal", "relaxed", "reliable", "resolute",
	"rich", "robust", "rosy", "rustic", "sage", "salty", "savory", "scarlet",
	"scenic", "serene", "sharp", "shining", "silky", "silver", "simple", "sincere",
	"sleek", "smart", "smooth", "snappy", "snowy", "solid", "steady", "swift",
	"tactful", "tall", "tame", "tangy", "teal", "tender", "terse", "thrifty",
	"tidy", "timely", "tranquil", "true", "unified", "upbeat", "upright", "urban",
	"useful", "valiant", "vast", "velvet", "verdant", "vibrant", "vigilant", "violet",
	"vivid", "vocal", "warm", "watchful", "welcome", "western", "whole", "wide",
	"wild", "willing", "wise", "witty", "yellow", "young", "zealous", "zesty",
}

var authorNouns = [256]string{
	"acorn", "agate", "albatross", "alder", "alpaca", "anchor", "antelope", "anvil",
	"apple", "apricot", "arch", "arrow", "aspen", "aster", "atlas", "atoll",
	"aurora", "avocet", "badger", "bamboo", "banyan", "barley", "basalt", "basin",
	"bayou", "beacon", "beagle", "beaver", "beech", "beetle", "belfry", "beryl",
	"bison", "bittern", "blossom", "bluff", "bobcat", "boulder", "bramble", "breeze",
	"bridge", "brook", "buckeye", "bunting", "butte", "cairn", "canary", "canyon",
	"caribou", "cascade", "cavern", "cedar", "chamois", "chestnut", "chive", "cicada",
	"cinder", "citadel", "citrine", "cliff", "cloud", "clover", "cobble", "comet",
	"compass", "condor", "conifer", "cougar", "cove", "coyote", "crane", "creek",
	"crest", "cricket", "crocus", "crow", "crystal", "curlew", "current", "cypress",
	"dahlia", "daisy", "darter", "dawn", "deer", "delta", "dingo", "dipper",
	"dolphin", "dove", "dragon", "drake", "drift", "dune", "eagle", "echo",
	"eddy", "egret", "elder", "elk", "elm", "ember", "ermine", "estuary",
	"falcon", "fawn", "fennel", "fern", "ferret", "field", "finch", "fjord",
	"flame", "flax", "flint", "flower", "foal", "forest", "forge", "fossil",
	"fox", "frost", "gale", "gannet", "garden", "garnet", "gazelle", "gecko",
	"geyser", "glacier", "glade", "glen", "gopher", "gorge", "granite", "grebe",
	"griffin", "grouse", "grove", "gull", "harbor", "hare", "hawk", "hazel",
	"heath", "hemlock", "heron", "hickory", "hill", "holly", "horizon", "hornet",
	"hound", "husky", "ibex", "ibis", "iguana", "impala", "inlet", "iris",
	"island", "ivy", "jackal", "jaguar", "jasper", "jay", "juniper", "kestrel",
	"kinglet", "kite", "kiwi", "knoll", "koala", "lagoon", "lake", "lantern",
	"lapwing", "larch", "lark", "laurel", "leaf", "ledge", "lemur", "leopard",
	"lichen", "lilac", "lily", "linden", "linnet", "lion", "lizard", "llama",
	"loon", "lotus", "lynx", "macaw", "magpie", "mallard", "maple", "marble",
	"marlin", "marmot", "marsh", "marten", "martin", "meadow", "merlin", "mesa",
	"meteor", "mica", "mink", "minnow", "mist", "monarch", "moon", "moose",
	"moss", "moth", "narwhal", "nebula", "nectar", "newt", "oak", "oasis",
	"obsidian", "ocelot", "onyx", "opal", "orbit", "orchid", "oriole", "osprey",
	"otter", "owl", "panda", "panther", "parrot", "pebble", "pelican", "penguin",
	"peony", "perch", "petrel", "phoenix", "pine", "planet", "plover", "poplar",
	"puffin", "puma", "quail", "quartz", "raven", "river", "spruce", "wren",
}

// formatAuthorFromBytes maps 4 bytes into <adjective>-<noun>-<xxx> (31 bits,
// zero modulo bias): raw[0] indexes authorAdjectives, raw[1] indexes
// authorNouns, and the low 15 bits of binary.BigEndian.Uint16(raw[2:4]) encode
// three lowercase Crockford Base32 characters.
func formatAuthorFromBytes(raw [4]byte) string {
	adj := authorAdjectives[raw[0]]
	noun := authorNouns[raw[1]]
	bits := binary.BigEndian.Uint16(raw[2:4])
	tag := [3]byte{
		crdt.CrockfordAlphabet[(bits>>10)&0x1F],
		crdt.CrockfordAlphabet[(bits>>5)&0x1F],
		crdt.CrockfordAlphabet[bits&0x1F],
	}
	return fmt.Sprintf("%s-%s-%s", adj, noun, string(tag[:]))
}

// GenerateAuthor generates a valid Author string (NP-CMD-AUTHOR-001) in the
// form <adjective>-<noun>-<xxx> using 256 adjectives, 256 nouns, and 3
// lowercase Crockford Base32 characters. When seed != nil, output is
// deterministic for the given seed within this implementation version.
func GenerateAuthor(seed *string, rng ForGeneratingRandomness) (string, error) {
	if seed != nil {
		if err := crdt.ValidateAssignables(*seed); err != nil {
			return "", NewError(CategoryValidationError, "invalid_value", "Invalid seed",
				fmt.Sprintf("seed contains disallowed characters: %v", err))
		}
		sum := sha3.Sum256([]byte("np-author-v2:" + *seed))
		return formatAuthorFromBytes([4]byte(sum[:4])), nil
	}

	var buf [4]byte
	if err := rng.Read(buf[:]); err != nil {
		return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "failed to generate random author", Cause: err})
	}
	return formatAuthorFromBytes(buf), nil
}
