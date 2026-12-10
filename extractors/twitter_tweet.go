package extractors

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

func (t *TwitterExtractor) extractTweet(tweet *goquery.Selection) string {
	if tweet == nil || tweet.Length() == 0 {
		return ""
	}

	// Get tweet text
	tweetText := findTweetTextElement(tweet)
	tweetHTML, _ := tweetText.Html()
	formattedText := t.formatTweetText(tweetHTML)

	// Get images
	images := t.extractImages(tweet)

	// Get user info and date
	userInfo := t.extractUserInfo(tweet)

	// Extract quoted tweet if present
	quotedContent := t.quotedTweetContent(tweet)

	var result strings.Builder
	result.WriteString(`<div class="tweet">`)
	result.WriteString(`<div class="tweet-header">`)
	fmt.Fprintf(&result, `<span class="tweet-author"><strong>%s</strong> <span class="tweet-handle">%s</span></span>`,
		userInfo.FullName, userInfo.Handle)

	if userInfo.Date != "" {
		fmt.Fprintf(&result, ` <a href="%s" class="tweet-date">%s</a>`, userInfo.Permalink, userInfo.Date)
	}

	result.WriteString(`</div>`)

	if formattedText != "" {
		fmt.Fprintf(&result, `<div class="tweet-text">%s</div>`, formattedText)
	}

	if len(images) > 0 {
		result.WriteString(`<div class="tweet-media">`)
		for _, img := range images {
			result.WriteString(img)
			result.WriteString("\n")
		}
		result.WriteString(`</div>`)
	}

	if quotedContent != "" {
		fmt.Fprintf(&result, `<blockquote class="quoted-tweet">%s</blockquote>`, quotedContent)
	}

	result.WriteString(`</div>`)
	return strings.TrimSpace(result.String())
}

// extractUserInfo extracts user information from a tweet
// TypeScript original code:
//
//	private extractUserInfo(tweet: Element): UserInfo {
//		const userInfo: UserInfo = {
//			fullName: '',
//			handle: '',
//			date: '',
//			permalink: ''
//		};
//
//		const nameElement = tweet.querySelector('[data-testid="User-Name"]');
//		if (!nameElement) return userInfo;
//
//		// Try to get name and handle from links first (main tweet structure)
//		const links = nameElement.querySelectorAll('a');
//		if (links.length >= 2) {
//			userInfo.fullName = links[0].textContent?.trim() || '';
//			userInfo.handle = links[1].textContent?.trim() || '';
//		}
//
//		// If links don't have the info, try to get from spans (quoted tweet structure)
//		if (!userInfo.fullName || !userInfo.handle) {
//			const fullNameSpan = nameElement.querySelector('span[style*="color: rgb(15, 20, 25)"] span');
//			if (fullNameSpan) {
//				userInfo.fullName = fullNameSpan.textContent?.trim() || '';
//			}
//
//			const handleSpan = nameElement.querySelector('span[style*="color: rgb(83, 100, 113)"]');
//			if (handleSpan) {
//				userInfo.handle = handleSpan.textContent?.trim() || '';
//			}
//		}
//
//		// Get timestamp information
//		const timestamp = tweet.querySelector('time');
//		if (timestamp) {
//			const datetime = timestamp.getAttribute('datetime');
//			if (datetime && datetime.length >= 10) {
//				userInfo.date = datetime.substring(0, 10); // YYYY-MM-DD format
//			}
//
//			// Get permalink from parent link
//			const timestampLink = timestamp.closest('a');
//			if (timestampLink) {
//				userInfo.permalink = timestampLink.getAttribute('href') || '';
//			}
//		}
//
//		return userInfo;
//	}
func (t *TwitterExtractor) extractUserInfo(tweet *goquery.Selection) UserInfo {
	userInfo := UserInfo{
		FullName:  "",
		Handle:    "",
		Date:      "",
		Permalink: "",
	}

	nameElement := tweet.Find(`[data-testid="User-Name"]`).First()
	if nameElement.Length() == 0 {
		return t.extractRedesignUserInfo(tweet)
	}

	// Try to get name and handle from links first (main tweet structure)
	links := nameElement.Find("a")
	if links.Length() >= 2 {
		userInfo.FullName = strings.TrimSpace(links.Eq(0).Text())
		userInfo.Handle = strings.TrimSpace(links.Eq(1).Text())
	}

	// If links don't have the info, try to get from spans (quoted tweet structure)
	if userInfo.FullName == "" || userInfo.Handle == "" {
		fullNameSpan := nameElement.Find(`span[style*="color: rgb(15, 20, 25)"] span`).First()
		if fullNameSpan.Length() > 0 {
			userInfo.FullName = strings.TrimSpace(fullNameSpan.Text())
		}

		handleSpan := nameElement.Find(`span[style*="color: rgb(83, 100, 113)"]`).First()
		if handleSpan.Length() > 0 {
			userInfo.Handle = strings.TrimSpace(handleSpan.Text())
		}
	}

	// Get timestamp information
	userInfo.Date, userInfo.Permalink = tweetTimestampInfo(tweet)

	return userInfo
}

// tweetTimestampInfo returns the date (YYYY-MM-DD) and permalink from a tweet's
// time element, or empty strings when either is absent.
func tweetTimestampInfo(tweet *goquery.Selection) (date, permalink string) {
	times := ownElements(tweet, "time")
	if len(times) == 0 {
		return "", ""
	}
	timestamp := times[0]
	if datetime, exists := timestamp.Attr("datetime"); exists && len(datetime) >= 10 {
		date = datetime[:10] // YYYY-MM-DD format
	}
	if timestampLink := timestamp.Closest("a"); timestampLink.Length() > 0 {
		if href, exists := timestampLink.Attr("href"); exists {
			permalink = href
		}
	}
	return date, permalink
}

// extractRedesignUserInfo extracts user info from redesigned X tweets that lack
// [data-testid="User-Name"] attributes.
func (t *TwitterExtractor) extractRedesignUserInfo(tweet *goquery.Selection) UserInfo {
	handle, id, statusHref, ok := findTweetStatusLink(tweet)
	if !ok {
		return UserInfo{}
	}

	info := UserInfo{
		Handle: "@" + handle,
	}

	targetPath := "/" + handle
	for _, a := range ownElements(tweet, "a[href]") {
		raw := strings.TrimSpace(a.AttrOr("href", ""))
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if strings.EqualFold(strings.TrimRight(parsed.Path, "/"), targetPath) {
			text := strings.TrimSpace(a.Text())
			if text != "" && !strings.HasPrefix(text, "@") {
				info.FullName = text
				break
			}
		}
	}

	date, permalink := tweetTimestampInfo(tweet)
	if date == "" {
		date = snowflakeDate(id)
	}
	if permalink == "" {
		permalink = statusHref
	}
	info.Date = date
	info.Permalink = t.resolveTweetPermalink(permalink)

	return info
}

func (t *TwitterExtractor) resolveTweetPermalink(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	baseStr := t.url
	if baseParsed, err := url.Parse(baseStr); err != nil || baseParsed.Host == "" {
		baseStr = "https://x.com"
	}
	base, err := url.Parse(baseStr)
	if err != nil {
		return raw
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return base.ResolveReference(ref).String()
}

// snowflakeDate derives the UTC YYYY-MM-DD date from a Twitter/X Snowflake ID.
func snowflakeDate(id string) string {
	if len(id) < 15 {
		return ""
	}
	val, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return ""
	}
	ms := int64((val >> 22) + 1288834974657)
	return time.UnixMilli(ms).UTC().Format("2006-01-02")
}
