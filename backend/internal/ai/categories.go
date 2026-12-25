package ai

import "strings"

// SmartCategories are the folder category buckets understood by the existing
// smart-folder dashboard query (category IN (...) AND score >= minScore).
var SmartCategories = []string{
	"people", "nature", "food", "animal", "building", "vehicle", "document", "indoor", "outdoor",
}

var categoryWords = map[string][]string{
	"people": {
		"person", "people", "man", "men", "woman", "women", "boy", "girl", "child", "children",
		"baby", "kid", "toddler", "teenager", "adult", "elderly", "face", "portrait", "selfie",
		"crowd", "group", "family", "couple", "bride", "groom", "friend", "player", "worker",
		"chef", "doctor", "nurse", "student", "teacher", "soldier", "police", "officer",
		"dancer", "singer", "actor", "model", "athlete", "swimmer", "skier", "surfer", "cyclist",
		"driver", "rider", "farmer", "fisherman", "artist", "musician", "photographer", "waiter",
		"bartender", "customer", "passenger", "audience", "spectator", "human", "lady", "guy",
		"gentleman", "grandmother", "grandfather", "mother", "father", "sister", "brother",
		"daughter", "son", "uncle", "aunt", "cousin", "neighbor", "pilot", "painter", "speaker",
	},
	"nature": {
		"nature", "landscape", "sky", "cloud", "clouds", "tree", "forest", "woods", "flower",
		"flowers", "plant", "grass", "leaf", "leaves", "mountain", "mountains", "hill", "valley",
		"river", "lake", "ocean", "sea", "beach", "coast", "shore", "waterfall", "sunset",
		"sunrise", "sun", "moon", "star", "stars", "snow", "ice", "glacier", "desert", "field",
		"meadow", "garden", "park", "jungle", "island", "volcano", "canyon", "cave", "rock",
		"stone", "wildlife", "horizon", "aurora", "rainbow", "storm", "lightning", "fog", "mist",
		"wave", "waves", "pond", "stream", "creek", "autumn", "spring", "summer", "winter",
		"blossom", "petal", "moss", "mushroom", "cactus", "palm", "pine", "bush", "shrub",
		"rainforest", "wetland", "marsh", "cliff", "dune", "bay", "lagoon", "reef", "coral",
		"underwater", "countryside", "water", "rain", "sunlight", "tree", "branch",
	},
	"food": {
		"food", "meal", "dish", "cuisine", "breakfast", "lunch", "dinner", "snack", "dessert",
		"drink", "beverage", "fruit", "vegetable", "meat", "bread", "cake", "pizza", "burger",
		"hamburger", "sandwich", "pasta", "noodle", "noodles", "rice", "soup", "salad", "sushi",
		"steak", "egg", "cheese", "milk", "coffee", "tea", "juice", "wine", "beer", "cocktail",
		"chocolate", "candy", "cookie", "cookies", "donut", "cream", "pie", "tart",
		"pastry", "croissant", "bagel", "toast", "pancake", "waffle", "taco", "burrito", "curry",
		"dumpling", "dumplings", "bun", "popcorn", "cereal", "sauce", "spice",
		"butter", "jam", "honey", "yogurt", "yoghurt", "cheesecake", "cupcake", "muffin",
		"brownie", "seafood", "shrimp", "lobster", "crab", "grill", "barbecue", "bbq", "restaurant",
	},
	"animal": {
		"animal", "dog", "puppy", "cat", "kitten", "bird", "parrot", "owl", "eagle", "duck",
		"chicken", "rooster", "cow", "bull", "horse", "pony", "sheep", "goat", "pig", "rabbit",
		"bunny", "deer", "elk", "moose", "fox", "wolf", "bear", "panda", "koala", "lion",
		"tiger", "leopard", "cheetah", "elephant", "giraffe", "zebra", "monkey", "gorilla",
		"chimpanzee", "kangaroo", "camel", "llama", "alpaca", "mouse", "rat", "squirrel",
		"hedgehog", "bat", "whale", "dolphin", "shark", "seal", "walrus", "octopus", "squid",
		"jellyfish", "crab", "lobster", "shrimp", "turtle", "tortoise", "snake", "lizard", "frog",
		"toad", "crocodile", "alligator", "dinosaur", "insect", "butterfly", "bee", "ant",
		"spider", "beetle", "dragonfly", "ladybug", "mosquito", "worm", "snail", "fish",
		"goldfish", "aquarium", "pet", "creature", "reptile", "mammal", "seabird", "penguin",
		"flamingo", "swan", "peacock", "turkey", "pigeon", "crow", "sparrow", "robin", "hawk",
		"falcon", "ostrich", "hippo", "rhino", "bison", "buffalo", "donkey", "mule", "raccoon",
		"skunk", "otter", "beaver", "hamster", "guinea", "pig",
	},
	"building": {
		"building", "architecture", "house", "home", "cabin", "cottage", "villa", "mansion",
		"apartment", "skyscraper", "tower", "castle", "palace", "church", "cathedral", "temple",
		"mosque", "synagogue", "chapel", "bridge", "arch", "gate", "wall", "fence", "roof",
		"window", "door", "stairs", "staircase", "balcony", "porch", "patio", "chimney",
		"monument", "statue", "landmark", "museum", "library", "school", "university", "hospital",
		"hotel", "restaurant", "cafe", "shop", "store", "mall", "market", "office", "factory",
		"warehouse", "barn", "farm", "lighthouse", "windmill", "watermill", "stadium", "arena",
		"theater", "theatre", "cinema", "station", "airport", "harbor", "harbour", "dock", "pier",
		"dam", "tunnel", "parking", "garage", "courtyard", "plaza", "square", "construction",
		"brick", "concrete", "ruins", "ruin", "pyramid", "pagoda", "dome", "spire", "gazebo",
		"pavilion", "greenhouse", "observatory", "bunker", "fort", "fortress", "prison",
		"barracks", "embassy", "city", "town", "village", "skyline", "rooftop", "interior",
	},
	"vehicle": {
		"vehicle", "car", "automobile", "sedan", "suv", "truck", "van", "bus", "minibus",
		"motorcycle", "motorbike", "scooter", "bicycle", "bike", "tricycle", "train",
		"locomotive", "subway", "tram", "streetcar", "airplane", "aircraft", "plane", "jet",
		"helicopter", "boat", "ship", "yacht", "sailboat", "ferry", "cruise", "canoe", "kayak",
		"raft", "submarine", "tractor", "bulldozer", "excavator", "crane", "ambulance", "taxi",
		"cab", "limousine", "rv", "camper", "trailer", "wagon", "cart", "carriage", "chariot",
		"sled", "sleigh", "skateboard", "wheelchair", "stroller", "rocket", "spacecraft",
		"shuttle", "balloon", "blimp", "glider", "drone", "barge", "tugboat", "speedboat",
		"gondola", "rickshaw", "tuk", "snowmobile", "atv", "jeep", "pickup", "convertible",
		"coupe", "hatchback", "minivan", "racecar", "kart",
	},
	"document": {
		"document", "paper", "book", "notebook", "letter", "envelope", "postcard", "card",
		"sign", "signage", "poster", "banner", "label", "stamp", "newspaper", "magazine",
		"journal", "diary", "map", "chart", "graph", "diagram", "plan", "blueprint",
		"certificate", "diploma", "receipt", "invoice", "ticket", "passport", "license", "form",
		"contract", "manuscript", "text", "handwriting", "calligraphy", "printed", "print",
		"page", "menu", "brochure", "flyer", "billboard", "screen", "monitor", "laptop",
		"computer", "keyboard", "tablet", "phone", "smartphone", "whiteboard", "blackboard",
		"chalkboard", "clipboard", "folder", "binder", "calendar", "comic",
	},
	"indoor": {
		"indoor", "indoors", "room", "bedroom", "bathroom", "kitchen", "living", "dining",
		"office", "classroom", "hallway", "corridor", "lobby", "basement", "attic", "garage",
		"closet", "pantry", "laundry", "nursery", "studio", "gym", "restaurant", "cafe", "shop",
		"store", "bar", "pub", "club", "theater", "theatre", "cinema", "museum", "gallery",
		"church", "hospital", "furniture", "sofa", "couch", "bed", "table", "chair", "desk",
		"shelf", "bookshelf", "cabinet", "wardrobe", "drawer", "lamp", "chandelier", "rug",
		"carpet", "curtain", "mirror", "sink", "toilet", "bathtub", "shower", "stove", "oven",
		"refrigerator", "fridge", "microwave", "television", "tv", "fireplace", "pillow",
		"blanket", "mattress", "counter", "ceiling", "floor", "staircase", "door", "window",
	},
	"outdoor": {
		"outdoor", "outdoors", "outside", "street", "road", "highway", "alley", "sidewalk",
		"pavement", "path", "trail", "park", "garden", "yard", "backyard", "field", "farm",
		"beach", "mountain", "forest", "desert", "lake", "river", "ocean", "sea", "sky",
		"landscape", "cityscape", "skyline", "bridge", "plaza", "square", "parking", "playground",
		"stadium", "campsite", "camping", "picnic", "campfire", "bonfire", "sunset", "sunrise",
		"night", "day", "cloudy", "sunny", "rain", "snow", "fog", "streetlight", "crosswalk",
		"traffic", "market", "bazaar", "festival", "carnival", "parade", "resort", "slope",
		"pier", "harbor", "harbour", "dock", "marina", "coastline", "countryside", "rural",
		"urban", "downtown", "rooftop", "balcony", "terrace", "patio", "porch", "fence", "wall",
		"ruins", "monument", "fountain", "tunnel", "intersection", "roundabout", "stop", "station",
		"airport", "lot", "hill", "valley", "waterfall", "island", "cliff", "dune", "snowy",
	},
}

var categoryWordsByBucket map[string]map[string]struct{}

func init() {
	categoryWordsByBucket = make(map[string]map[string]struct{}, len(categoryWords))
	for cat, words := range categoryWords {
		set := make(map[string]struct{}, len(words))
		for _, w := range words {
			set[w] = struct{}{}
		}
		categoryWordsByBucket[cat] = set
	}
}

// CategoriesForTag returns the smart-folder buckets a RAM++ tag belongs to.
func CategoriesForTag(tag string) []string {
	words := strings.Fields(strings.ToLower(tag))
	if len(words) == 0 {
		return nil
	}
	// Strip punctuation from each word so "dog," still matches.
	clean := make([]string, 0, len(words))
	for _, w := range words {
		w = strings.Trim(w, ".,!?;:'\"()[]{}")
		if w != "" {
			clean = append(clean, w)
		}
	}
	var out []string
	for _, cat := range SmartCategories {
		set := categoryWordsByBucket[cat]
		for _, w := range clean {
			if _, ok := set[w]; ok {
				out = append(out, cat)
				break
			}
		}
	}
	// A couple of multi-word exceptions.
	lower := strings.ToLower(tag)
	if lower == "hot dog" {
		out = appendUnique(out, "food")
	} else if strings.Contains(lower, "guinea pig") {
		out = appendUnique(out, "animal")
	}
	return out
}

func appendUnique(list []string, item string) []string {
	for _, x := range list {
		if x == item {
			return list
		}
	}
	return append(list, item)
}
