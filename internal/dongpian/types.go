package dongpian

type CatalogCard struct {
	ID          string
	WorkID      string
	Title       string
	ContentKind string
	Year        int
	Area        string
	Language    string
	Genres      []string
	Actors      []string
	Directors   []string
	PosterURL   string
	BackdropURL string
	Remarks     string
	Description string
	HeatValue   float64
	Score       string
	Playable    bool
}

type FeedSection struct {
	ID       string
	Title    string
	Subtitle string
	Cards    []CatalogCard
}

type HomeFeed struct {
	Sections []FeedSection
}

type BrowseQuery struct {
	Query   string
	Kind    string
	Genre   string
	Area    string
	Year    string
	Sort    string
	Page    int
	Limit   int
	Filters map[string]string
}

type BrowsePage struct {
	Cards   []CatalogCard
	Page    int
	HasMore bool
}

type WorkDetail struct {
	Card                CatalogCard
	Description         string
	EpisodeProgressText string
}

type EpisodeItem struct {
	ID            string
	Number        int
	Track         string
	Key           string
	Title         string
	Token         string
	PlaybackCount int
}

type EpisodePage struct {
	Episodes   []EpisodeItem
	Offset     int
	Limit      int
	TotalCount int
	HasMore    bool
}

type LineOption struct {
	ID               string
	ProviderID       string
	Label            string
	URL              string
	URLKind          string
	ResolveRequired  bool
	PreferenceWeight int
	Quality          string
}

type EpisodeResolve struct {
	EpisodeID        string
	EpisodeToken     string
	DisplayName      string
	EpisodeNumber    int
	PrevEpisodeToken string
	NextEpisodeToken string
	Lines            []LineOption
}

type ResolvedStream struct {
	StreamURL    string
	URLKind      string
	ProviderID   string
	LineID       string
	Label        string
	Headers      map[string]string
	EpisodeID    string
	EpisodeToken string
	DisplayName  string
	Lines        []LineOption
}
