package analysis

// Signal deliberately carries no raw text, names or record identifiers.
// The model can reason about the timing and the matching rule only.
type Signal struct {
	Category string `json:"category"`
	Level    string `json:"level"`
	Topic    string `json:"topic"`
	Count    int    `json:"count"`
	Delta    int64  `json:"deltaMs"`
	Scope    string `json:"scope"`
	Match    string `json:"match"`
}
type Evidence struct {
	Signal
	ID      int64  `json:"id"`
	Time    int64  `json:"time"`
	Agent   string `json:"agent"`
	Source  string `json:"source,omitempty"`
	Message string `json:"message"`
	Title   string `json:"title"`
}

func Topic(in Input) (string, string) {
	g := match(in)
	return g.topic, g.title
}
