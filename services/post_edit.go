package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/bluesky-social/indigo/api/atproto"
	"github.com/bluesky-social/indigo/api/bsky"
	"github.com/bluesky-social/indigo/xrpc"
)

const (
	editPostTimeout            = 45 * time.Second
	defaultEditConfirmInterval = 1 * time.Second
	defaultEditConfirmAttempts = 15
	maxEditPostTextBytes       = 3000
	maxPostLangs               = 3
)

var allowedEditSelfLabels = map[string]bool{
	"sexual":        true,
	"nudity":        true,
	"porn":          true,
	"graphic-media": true,
}

func (s *PostBuilderService) editConfirmInterval() time.Duration {
	if s.editPollInterval > 0 {
		return s.editPollInterval
	}
	return defaultEditConfirmInterval
}

func (s *PostBuilderService) editConfirmAttempts() int {
	if s.editMaxAttempts > 0 {
		return s.editMaxAttempts
	}
	return defaultEditConfirmAttempts
}

func fetchRawPostRecordPreservingNumbers(ctx context.Context, c *xrpc.Client, repo, rkey string) (string, map[string]interface{}, error) {
	var rawResp struct {
		URI   string          `json:"uri"`
		CID   string          `json:"cid"`
		Value json.RawMessage `json:"value"`
	}
	params := map[string]interface{}{
		"repo":       repo,
		"collection": "app.bsky.feed.post",
		"rkey":       rkey,
	}
	if err := c.Do(ctx, xrpc.Query, "", "com.atproto.repo.getRecord", params, nil, &rawResp); err != nil {
		return "", nil, err
	}
	if len(rawResp.Value) == 0 {
		return "", nil, codedError(ErrCodeEditPostChanged)
	}
	dec := json.NewDecoder(bytes.NewReader(rawResp.Value))
	dec.UseNumber()
	var record map[string]interface{}
	if err := dec.Decode(&record); err != nil {
		return "", nil, fmt.Errorf("failed to decode post record: %w", err)
	}
	if recType, ok := record["$type"].(string); ok && recType != "" && recType != "app.bsky.feed.post" {
		return "", nil, codedError(ErrCodeEditPostChanged)
	}
	return rawResp.CID, record, nil
}

func parseJSONInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}

func shouldExpandLinkFacet(href, displayText string) bool {
	href = strings.TrimSpace(href)
	displayText = strings.TrimSpace(displayText)
	if href == "" || displayText == "" || strings.ContainsAny(displayText, " \t\r\n") {
		return false
	}
	hrefURL, err := url.Parse(href)
	if err != nil || (hrefURL.Scheme != "http" && hrefURL.Scheme != "https") || hrefURL.Hostname() == "" {
		return false
	}
	trimmed := strings.TrimSuffix(strings.TrimSuffix(displayText, "…"), "...")
	candidate := trimmed
	if !strings.HasPrefix(strings.ToLower(candidate), "http://") && !strings.HasPrefix(strings.ToLower(candidate), "https://") {
		candidate = "https://" + candidate
	}
	candURL, err := url.Parse(candidate)
	if err != nil || candURL.Hostname() == "" {
		return false
	}
	normHost := func(h string) string {
		h = strings.ToLower(h)
		return strings.TrimPrefix(h, "www.")
	}
	if normHost(hrefURL.Hostname()) != normHost(candURL.Hostname()) {
		return false
	}
	return true
}

func expandEditableText(record map[string]interface{}) string {
	text, _ := record["text"].(string)
	rawFacets, ok := record["facets"].([]interface{})
	if !ok || len(rawFacets) == 0 || text == "" {
		return text
	}

	type linkSpan struct {
		start int
		end   int
		uri   string
	}
	var spans []linkSpan
	for _, rf := range rawFacets {
		fm, ok := rf.(map[string]interface{})
		if !ok {
			continue
		}
		idxMap, ok := fm["index"].(map[string]interface{})
		if !ok {
			continue
		}
		start, okS := parseJSONInt(idxMap["byteStart"])
		end, okE := parseJSONInt(idxMap["byteEnd"])
		if !okS || !okE || start < 0 || end <= start || end > len(text) {
			continue
		}
		feats, ok := fm["features"].([]interface{})
		if !ok {
			continue
		}
		for _, feat := range feats {
			featMap, ok := feat.(map[string]interface{})
			if !ok {
				continue
			}
			featType, _ := featMap["$type"].(string)
			uri, _ := featMap["uri"].(string)
			if featType == "app.bsky.richtext.facet#link" && uri != "" {
				spans = append(spans, linkSpan{start: start, end: end, uri: uri})
				break
			}
		}
	}
	if len(spans) == 0 {
		return text
	}

	sort.Slice(spans, func(i, j int) bool {
		return spans[i].start < spans[j].start
	})

	var b strings.Builder
	cursor := 0
	for _, sp := range spans {
		if sp.start < cursor {
			continue
		}
		b.WriteString(text[cursor:sp.start])
		seg := text[sp.start:sp.end]
		if shouldExpandLinkFacet(sp.uri, seg) {
			b.WriteString(sp.uri)
		} else {
			b.WriteString(seg)
		}
		cursor = sp.end
	}
	b.WriteString(text[cursor:])
	return b.String()
}

func extractRecordMediaMap(record map[string]interface{}) map[string]interface{} {
	embed, ok := record["embed"].(map[string]interface{})
	if !ok || embed == nil {
		return nil
	}
	if embedType, _ := embed["$type"].(string); embedType == "app.bsky.embed.recordWithMedia" {
		media, _ := embed["media"].(map[string]interface{})
		return media
	}
	return embed
}

func extractRecordImageItems(record map[string]interface{}) []map[string]interface{} {
	media := extractRecordMediaMap(record)
	if media == nil {
		return nil
	}
	mediaType, _ := media["$type"].(string)
	switch mediaType {
	case "app.bsky.embed.images":
		rawImgs, _ := media["images"].([]interface{})
		items := make([]map[string]interface{}, 0, len(rawImgs))
		for _, raw := range rawImgs {
			if m, ok := raw.(map[string]interface{}); ok {
				items = append(items, m)
			}
		}
		return items
	case "app.bsky.embed.gallery":
		rawItems, _ := media["items"].([]interface{})
		items := make([]map[string]interface{}, 0, len(rawItems))
		for _, raw := range rawItems {
			if m, ok := raw.(map[string]interface{}); ok {
				if _, hasAlt := m["alt"].(string); hasAlt {
					items = append(items, m)
				}
			}
		}
		return items
	default:
		return nil
	}
}

func extractViewImagesFromPostView(post *bsky.FeedDefs_PostView) []EditableImageDTO {
	if post == nil || post.Embed == nil {
		return nil
	}
	var out []EditableImageDTO
	addViewImages := func(imgs []*bsky.EmbedImages_ViewImage) {
		for _, img := range imgs {
			if img == nil {
				continue
			}
			item := EditableImageDTO{Alt: img.Alt, Thumb: img.Thumb}
			if img.AspectRatio != nil {
				item.Width = img.AspectRatio.Width
				item.Height = img.AspectRatio.Height
			}
			out = append(out, item)
		}
	}
	addGalleryView := func(items []*bsky.EmbedGallery_View_Items_Elem) {
		for _, gItem := range items {
			if gItem != nil && gItem.EmbedGallery_ViewImage != nil {
				gv := gItem.EmbedGallery_ViewImage
				item := EditableImageDTO{Alt: gv.Alt, Thumb: gv.Thumbnail}
				if gv.AspectRatio != nil {
					item.Width = gv.AspectRatio.Width
					item.Height = gv.AspectRatio.Height
				}
				out = append(out, item)
			}
		}
	}
	switch {
	case post.Embed.EmbedImages_View != nil:
		addViewImages(post.Embed.EmbedImages_View.Images)
	case post.Embed.EmbedGallery_View != nil:
		addGalleryView(post.Embed.EmbedGallery_View.Items)
	case post.Embed.EmbedRecordWithMedia_View != nil && post.Embed.EmbedRecordWithMedia_View.Media != nil:
		m := post.Embed.EmbedRecordWithMedia_View.Media
		if m.EmbedImages_View != nil {
			addViewImages(m.EmbedImages_View.Images)
		} else if m.EmbedGallery_View != nil {
			addGalleryView(m.EmbedGallery_View.Items)
		}
	}
	return out
}

func buildEditableImages(record map[string]interface{}, authorDID string, postView *bsky.FeedDefs_PostView) []EditableImageDTO {
	recItems := extractRecordImageItems(record)
	if len(recItems) == 0 {
		return []EditableImageDTO{}
	}
	viewImgs := extractViewImagesFromPostView(postView)
	out := make([]EditableImageDTO, 0, len(recItems))
	for i, item := range recItems {
		alt, _ := item["alt"].(string)
		dto := EditableImageDTO{Alt: alt}
		if i < len(viewImgs) {
			dto.Thumb = viewImgs[i].Thumb
			dto.Width = viewImgs[i].Width
			dto.Height = viewImgs[i].Height
		}
		if dto.Thumb == "" && authorDID != "" {
			if imgObj, ok := item["image"].(map[string]interface{}); ok {
				if refObj, ok := imgObj["ref"].(map[string]interface{}); ok {
					if link, _ := refObj["$link"].(string); link != "" {
						dto.Thumb = fmt.Sprintf("https://cdn.bsky.app/img/feed_thumbnail/plain/%s/%s@jpeg", authorDID, link)
					}
				}
			}
		}
		if dto.Width == 0 || dto.Height == 0 {
			if ar, ok := item["aspectRatio"].(map[string]interface{}); ok {
				if w, ok := parseJSONInt(ar["width"]); ok {
					dto.Width = int64(w)
				}
				if h, ok := parseJSONInt(ar["height"]); ok {
					dto.Height = int64(h)
				}
			}
		}
		out = append(out, dto)
	}
	return out
}

func canAddSelfLabelsToRecord(record map[string]interface{}) bool {
	if rawLabels, exists := record["labels"]; exists && rawLabels != nil {
		labelMap, ok := rawLabels.(map[string]interface{})
		if !ok {
			return false
		}
		labelType, _ := labelMap["$type"].(string)
		if labelType != "com.atproto.label.defs#selfLabels" {
			return false
		}
	}
	media := extractRecordMediaMap(record)
	if media == nil {
		return false
	}
	mediaType, _ := media["$type"].(string)
	switch mediaType {
	case "app.bsky.embed.images", "app.bsky.embed.gallery", "app.bsky.embed.video", "app.bsky.embed.external":
		return true
	default:
		return false
	}
}

func extractKnownSelfLabelsFromRawRecord(record map[string]interface{}) []string {
	labelMap, ok := record["labels"].(map[string]interface{})
	if !ok || labelMap == nil {
		return []string{}
	}
	if labelType, _ := labelMap["$type"].(string); labelType != "" && labelType != "com.atproto.label.defs#selfLabels" {
		return []string{}
	}
	rawVals, ok := labelMap["values"].([]interface{})
	if !ok {
		return []string{}
	}
	out := []string{}
	seen := make(map[string]bool)
	for _, rv := range rawVals {
		vm, ok := rv.(map[string]interface{})
		if !ok {
			continue
		}
		val, _ := vm["val"].(string)
		if allowedEditSelfLabels[val] && !seen[val] {
			seen[val] = true
			out = append(out, val)
		}
	}
	return out
}

func extractAllSelfLabelValuesFromRawRecord(record map[string]interface{}) []string {
	labelMap, ok := record["labels"].(map[string]interface{})
	if !ok || labelMap == nil {
		return nil
	}
	var out []string
	switch rawVals := labelMap["values"].(type) {
	case []interface{}:
		for _, rv := range rawVals {
			if vm, ok := rv.(map[string]interface{}); ok {
				if val, _ := vm["val"].(string); val != "" {
					out = append(out, val)
				}
			}
		}
	case []map[string]interface{}:
		for _, vm := range rawVals {
			if val, _ := vm["val"].(string); val != "" {
				out = append(out, val)
			}
		}
	}
	return out
}

func extractLangsFromRawRecord(record map[string]interface{}) []string {
	switch rawLangs := record["langs"].(type) {
	case []string:
		out := make([]string, 0, len(rawLangs))
		for _, s := range rawLangs {
			if clean := strings.TrimSpace(s); clean != "" {
				out = append(out, clean)
			}
		}
		return out
	case []interface{}:
		out := make([]string, 0, len(rawLangs))
		for _, item := range rawLangs {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return []string{}
	}
}

func normalizePostLangs(langs []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, l := range langs {
		clean := strings.TrimSpace(l)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
		if len(out) >= maxPostLangs {
			break
		}
	}
	return out
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func applyImageAltTextsToRawRecord(record map[string]interface{}, alts []string) ([]string, bool) {
	items := extractRecordImageItems(record)
	if len(items) == 0 {
		return nil, false
	}
	changed := false
	currentAlts := make([]string, len(items))
	for i, item := range items {
		oldAlt, _ := item["alt"].(string)
		if i < len(alts) {
			if alts[i] != oldAlt {
				item["alt"] = alts[i]
				changed = true
			}
			currentAlts[i] = alts[i]
		} else {
			currentAlts[i] = oldAlt
		}
	}
	return currentAlts, changed
}

func applyAddedSelfLabelsToRawRecord(record map[string]interface{}, added []string) bool {
	if len(added) == 0 {
		return false
	}
	var existingValues []map[string]interface{}
	seen := make(map[string]bool)

	if rawLabels, exists := record["labels"]; exists && rawLabels != nil {
		labelMap, ok := rawLabels.(map[string]interface{})
		if !ok {
			return false
		}
		if labelType, _ := labelMap["$type"].(string); labelType != "" && labelType != "com.atproto.label.defs#selfLabels" {
			return false
		}
		if rawVals, ok := labelMap["values"].([]interface{}); ok {
			for _, rv := range rawVals {
				if vm, ok := rv.(map[string]interface{}); ok {
					existingValues = append(existingValues, vm)
					if val, _ := vm["val"].(string); val != "" {
						seen[val] = true
					}
				}
			}
		}
	}

	changed := false
	for _, rawVal := range added {
		val := strings.TrimSpace(rawVal)
		if val == "" || !allowedEditSelfLabels[val] || seen[val] {
			continue
		}
		seen[val] = true
		existingValues = append(existingValues, map[string]interface{}{"val": val})
		changed = true
	}
	if !changed {
		return false
	}
	record["labels"] = map[string]interface{}{
		"$type":  "com.atproto.label.defs#selfLabels",
		"values": existingValues,
	}
	return true
}

func isInvalidSwapError(err error) bool {
	if err == nil {
		return false
	}
	var xrpcErr *xrpc.XRPCError
	if errors.As(err, &xrpcErr) && xrpcErr.ErrStr == "InvalidSwap" {
		return true
	}
	return false
}

func (s *PostBuilderService) GetEditablePost(uri string) (*EditablePostDTO, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	var out *EditablePostDTO
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		repo, collection, rkey, ok := parseATURI(uri)
		if !ok || collection != "app.bsky.feed.post" {
			return fmt.Errorf("invalid post uri")
		}
		if c.Auth == nil || repo != c.Auth.Did {
			return codedError(ErrCodeEditNotAuthor)
		}

		pdsCID, record, err := fetchRawPostRecordPreservingNumbers(ctx, c, repo, rkey)
		if err != nil {
			return err
		}

		var postView *bsky.FeedDefs_PostView
		indexedAt, _ := record["createdAt"].(string)
		editedAt := ""

		if postRes, pvErr := bsky.FeedGetPosts(ctx, c, []string{uri}); pvErr == nil && postRes != nil && len(postRes.Posts) > 0 && postRes.Posts[0] != nil {
			postView = postRes.Posts[0]
			if postView.IndexedAt != "" {
				indexedAt = postView.IndexedAt
			}
			editedAt = GetPostEditedAt(postView.Uri, postView.Cid)
		}

		if editedAt != "" {
			return codedError(ErrCodeEditAlreadyEdited)
		}

		if postView != nil && postView.Cid != "" && pdsCID != "" && postView.Cid != pdsCID {
			return codedError(ErrCodeEditPostChanged)
		}

		out = &EditablePostDTO{
			URI:              uri,
			CID:              pdsCID,
			Text:             expandEditableText(record),
			Langs:            extractLangsFromRawRecord(record),
			Images:           buildEditableImages(record, repo, postView),
			SelfLabels:       extractKnownSelfLabelsFromRawRecord(record),
			CanAddSelfLabels: canAddSelfLabelsToRecord(record),
			HasEmbed:         record["embed"] != nil,
			IndexedAt:        indexedAt,
			EditedAt:         editedAt,
		}
		return nil
	})
	return out, err
}

func (s *PostBuilderService) EditPost(input *EditPostInputDTO) (*EditPostResultDTO, error) {
	if input == nil {
		return nil, fmt.Errorf("edit post input is required")
	}
	ctx, cancel := s.clientMgr.NewContextTimeout(editPostTimeout)
	defer cancel()

	var out *EditPostResultDTO
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		repo, collection, rkey, ok := parseATURI(input.URI)
		if !ok || collection != "app.bsky.feed.post" {
			return fmt.Errorf("invalid post uri")
		}
		if c.Auth == nil || repo != c.Auth.Did {
			return codedError(ErrCodeEditNotAuthor)
		}

		currentCID, record, err := fetchRawPostRecordPreservingNumbers(ctx, c, repo, rkey)
		if err != nil {
			return err
		}
		if input.OriginalCID != "" && currentCID != input.OriginalCID {
			return codedError(ErrCodeEditPostChanged)
		}

		hasEmbed := record["embed"] != nil
		currentText, _ := record["text"].(string)
		finalText := currentText
		changed := false

		if input.TextChanged {
			if len(input.Text) > maxEditPostTextBytes {
				return codedError(ErrCodeEditTooLong)
			}
			if strings.TrimSpace(input.Text) == "" && !hasEmbed {
				return codedError(ErrCodeEditEmptyPost)
			}
			record["text"] = input.Text
			finalText = input.Text
			facets := ParseFacets(ctx, c, input.Text)
			if len(facets) > 0 {
				record["facets"] = facets
			} else {
				delete(record, "facets")
			}
			changed = true
		} else if strings.TrimSpace(currentText) == "" && !hasEmbed {
			return codedError(ErrCodeEditEmptyPost)
		}

		existingLangs := extractLangsFromRawRecord(record)
		nextLangs := normalizePostLangs(input.Langs)
		if !stringSlicesEqual(existingLangs, nextLangs) {
			if len(nextLangs) > 0 {
				record["langs"] = nextLangs
			} else {
				delete(record, "langs")
			}
			changed = true
		}

		var finalAlts []string
		if len(input.ImageAlts) > 0 {
			var altsChanged bool
			finalAlts, altsChanged = applyImageAltTextsToRawRecord(record, input.ImageAlts)
			if altsChanged {
				changed = true
			}
		} else {
			for _, item := range extractRecordImageItems(record) {
				alt, _ := item["alt"].(string)
				finalAlts = append(finalAlts, alt)
			}
		}

		if applyAddedSelfLabelsToRawRecord(record, input.AddedSelfLabels) {
			changed = true
		}

		if !changed {
			return codedError(ErrCodeEditNoChanges)
		}

		swapCID := input.OriginalCID
		if swapCID == "" {
			swapCID = currentCID
		}

		putBody := map[string]interface{}{
			"repo":       repo,
			"collection": "app.bsky.feed.post",
			"rkey":       rkey,
			"record":     record,
			"swapRecord": swapCID,
		}
		var putOut atproto.RepoPutRecord_Output
		if err := c.Do(ctx, xrpc.Procedure, "application/json", "com.atproto.repo.putRecord", nil, putBody, &putOut); err != nil {
			if isInvalidSwapError(err) {
				return codedError(ErrCodeEditPostChanged)
			}
			return err
		}

		newCID := putOut.Cid
		if newCID == "" {
			return codedError(ErrCodeEditNotConfirmed)
		}

		confirmed := false
		editedAt := ""
		maxAttempts := s.editConfirmAttempts()
		interval := s.editConfirmInterval()

		for attempt := 0; attempt < maxAttempts; attempt++ {
			postRes, pollErr := bsky.FeedGetPosts(ctx, c, []string{input.URI})
			if pollErr == nil && postRes != nil && len(postRes.Posts) > 0 && postRes.Posts[0] != nil && postRes.Posts[0].Cid == newCID {
				confirmed = true
				editedAt = GetPostEditedAt(input.URI, newCID)
				break
			}
			if attempt+1 < maxAttempts {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(interval):
				}
			}
		}

		if !confirmed {
			return codedError(ErrCodeEditNotConfirmed)
		}

		if editedAt == "" {
			editedAt = nowISO8601()
		}
		CachePostEditedAt(input.URI, newCID, editedAt)

		out = &EditPostResultDTO{
			URI:       input.URI,
			CID:       newCID,
			Text:      finalText,
			EditedAt:  editedAt,
			Langs:     extractLangsFromRawRecord(record),
			ImageAlts: finalAlts,
			Labels:    extractAllSelfLabelValuesFromRawRecord(record),
		}
		return nil
	})

	return out, err
}
