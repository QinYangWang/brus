package ai

type Usage struct {
	Input            int           `json:"input"`
	Output           int           `json:"output"`
	CachedInput      int           `json:"cachedInput,omitempty"`
	CostUSD          float64       `json:"costUSD,omitempty"`
	CacheRead        int           `json:"cacheRead,omitempty"`
	CacheWrite       int           `json:"cacheWrite,omitempty"`
	CacheWrite1h     int           `json:"cacheWrite1h,omitempty"`
	Reasoning        *int          `json:"reasoning,omitempty"`
	ImageOutput      *int          `json:"imageOutput,omitempty"`
	TotalTokens      int           `json:"totalTokens,omitempty"`
	Cost             CostBreakdown `json:"cost"`
	CostFromProvider bool          `json:"costFromProvider,omitempty"`
}

type counts struct {
	Input               int `json:"input_tokens"`
	Output              int `json:"output_tokens"`
	TotalTokens         int `json:"total_tokens"`
	CacheWrite          int `json:"cache_creation_input_tokens"`
	CacheRead           int `json:"cache_read_input_tokens"`
	OutputTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	InputTokensDetails struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"input_tokens_details"`
}
