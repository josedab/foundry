package eval

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// computeBLEU calculates a simplified BLEU score (unigram precision).
func computeBLEU(output, reference string) (float64, string, error) {
	if reference == "" {
		return 0, "no reference provided", fmt.Errorf("BLEU requires a reference")
	}

	outTokens := tokenize(output)
	refTokens := tokenize(reference)

	if len(outTokens) == 0 {
		return 0, "empty output", nil
	}

	refCounts := make(map[string]int)
	for _, t := range refTokens {
		refCounts[t]++
	}

	matches := 0
	for _, t := range outTokens {
		if refCounts[t] > 0 {
			matches++
			refCounts[t]--
		}
	}

	precision := float64(matches) / float64(len(outTokens))

	// Brevity penalty
	bp := 1.0
	if len(outTokens) < len(refTokens) {
		bp = math.Exp(1 - float64(len(refTokens))/float64(len(outTokens)))
	}

	score := bp * precision
	return score, fmt.Sprintf("precision=%.3f bp=%.3f matches=%d/%d", precision, bp, matches, len(outTokens)), nil
}

// computeROUGE calculates ROUGE-L (longest common subsequence) F1 score.
func computeROUGE(output, reference string) (float64, string, error) {
	if reference == "" {
		return 0, "no reference provided", fmt.Errorf("ROUGE requires a reference")
	}

	outTokens := tokenize(output)
	refTokens := tokenize(reference)

	if len(outTokens) == 0 || len(refTokens) == 0 {
		return 0, "empty output or reference", nil
	}

	lcsLen := longestCommonSubsequence(outTokens, refTokens)
	precision := float64(lcsLen) / float64(len(outTokens))
	recall := float64(lcsLen) / float64(len(refTokens))

	if precision+recall == 0 {
		return 0, "no overlap", nil
	}

	f1 := 2 * precision * recall / (precision + recall)
	return f1, fmt.Sprintf("lcs=%d precision=%.3f recall=%.3f", lcsLen, precision, recall), nil
}

func longestCommonSubsequence(a, b []string) int {
	m, n := len(a), len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else {
				dp[i][j] = max(dp[i-1][j], dp[i][j-1])
			}
		}
	}
	return dp[m][n]
}

func computeExactMatch(output, reference string) (float64, string, error) {
	if strings.TrimSpace(output) == strings.TrimSpace(reference) {
		return 1.0, "exact match", nil
	}
	return 0.0, "no match", nil
}

func computeContains(output string, config map[string]interface{}) (float64, string, error) {
	keywords, ok := config["keywords"].([]interface{})
	if !ok || len(keywords) == 0 {
		return 0, "no keywords configured", fmt.Errorf("contains metric requires keywords config")
	}

	matches := 0
	lower := strings.ToLower(output)
	for _, kw := range keywords {
		if s, ok := kw.(string); ok && strings.Contains(lower, strings.ToLower(s)) {
			matches++
		}
	}

	score := float64(matches) / float64(len(keywords))
	return score, fmt.Sprintf("%d/%d keywords found", matches, len(keywords)), nil
}

func computeJSONValid(output string) (float64, string, error) {
	var js json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &js); err != nil {
		return 0.0, "invalid JSON", nil
	}
	return 1.0, "valid JSON", nil
}

func computeLengthRange(output string, config map[string]interface{}) (float64, string, error) {
	minLen := 0
	maxLen := math.MaxInt32
	if v, ok := config["min"].(float64); ok {
		minLen = int(v)
	}
	if v, ok := config["max"].(float64); ok {
		maxLen = int(v)
	}

	length := len(output)
	if length >= minLen && length <= maxLen {
		return 1.0, fmt.Sprintf("length %d within [%d, %d]", length, minLen, maxLen), nil
	}
	return 0.0, fmt.Sprintf("length %d outside [%d, %d]", length, minLen, maxLen), nil
}

func tokenize(text string) []string {
	text = strings.ToLower(text)
	return strings.Fields(text)
}

func clampScore(score float64) float64 {
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
}
