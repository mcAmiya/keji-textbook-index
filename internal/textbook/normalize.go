package textbook

import (
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

const unlabelled = "未标注"

var dimensionNames = map[string]string{
	"zxxxd": "学段",
	"zxxnj": "年级",
	"zxxxk": "学科",
	"zxxbb": "版本",
	"zxxcc": "册次",
	"zxxlb": "特殊教育类型",
	"bknd":  "学年",
}

var isbnPattern = regexp.MustCompile(`(97[89][0-9]{10})`)

// normalizeMetadata turns the detail payload's tagged dimensions into stable
// filters. A missing dimension is retained as 未标注 instead of dropping or
// silently guessing a book's stage, grade, edition or volume.
func normalizeMetadata(entry catalogEntry, detail detailPayload, pdf tiItem, cfg Config) Metadata {
	tags := detail.TagList
	if len(tags) == 0 {
		tags = entry.TagList
	}
	normalizedTags := make([]TagValue, 0, len(tags))
	seenTag := make(map[string]bool, len(tags))
	first := make(map[string]string)
	for _, tag := range tags {
		id := strings.TrimSpace(tag.TagDimensionID)
		name := strings.TrimSpace(tag.TagName)
		if id == "" || name == "" {
			continue
		}
		key := id + "\x00" + name
		if seenTag[key] {
			continue
		}
		seenTag[key] = true
		display := dimensionNames[id]
		if display == "" {
			display = id
		}
		normalizedTags = append(normalizedTags, TagValue{DimensionID: id, Dimension: display, Name: name})
		if _, exists := first[id]; !exists {
			first[id] = name
		}
	}
	sort.Slice(normalizedTags, func(i, j int) bool {
		if normalizedTags[i].DimensionID != normalizedTags[j].DimensionID {
			return normalizedTags[i].DimensionID < normalizedTags[j].DimensionID
		}
		return normalizedTags[i].Name < normalizedTags[j].Name
	})

	facet := func(dimension string) string {
		if value := strings.TrimSpace(first[dimension]); value != "" {
			return value
		}
		return unlabelled
	}

	title := detail.displayTitle(entry.displayTitle())
	publisherNames := make([]string, 0)
	seenPublisher := make(map[string]bool)
	for _, provider := range detail.ProviderList {
		name := strings.TrimSpace(provider.Name)
		if name == "" || seenPublisher[name] {
			continue
		}
		seenPublisher[name] = true
		publisherNames = append(publisherNames, name)
	}

	resourceType := strings.TrimSpace(detail.ResourceTypeCode)
	if resourceType == "" {
		resourceType = entry.ResourceTypeCode
	}
	updatedAt := strings.TrimSpace(detail.UpdateTime)
	if updatedAt == "" {
		updatedAt = strings.TrimSpace(entry.UpdateTime)
	}
	createdAt := strings.TrimSpace(detail.CreateTime)
	if createdAt == "" {
		createdAt = strings.TrimSpace(entry.CreateTime)
	}
	cover := ""
	for _, raw := range detail.CustomProperties.Thumbnails {
		if err := validateHTTPURL(raw); err == nil {
			cover = canonicalizeOfficialAssetURLOnHost(raw, cfg.PDFHosts)
			break
		}
	}

	pdfURLs := publicAssetURLs(pdf.Storages, cfg.PDFHosts)
	officialURL := ""
	if len(pdfURLs) > 0 {
		officialURL = pdfURLs[0]
	}
	originalName := ""
	parsed, err := url.Parse(officialURL)
	if err == nil {
		if decoded, decodeErr := url.PathUnescape(path.Base(parsed.EscapedPath())); decodeErr == nil {
			originalName = decoded
		} else {
			originalName = path.Base(parsed.Path)
		}
		if strings.ContainsAny(originalName, `/\`) || originalName == "." || originalName == ".." {
			originalName = ""
		}
	}

	return Metadata{
		Title:             title,
		Stage:             facet("zxxxd"),
		Grade:             facet("zxxnj"),
		Subject:           facet("zxxxk"),
		Edition:           facet("zxxbb"),
		Volume:            facet("zxxcc"),
		SpecialEducation:  facet("zxxlb"),
		SchoolYear:        facet("bknd"),
		Publisher:         strings.Join(publisherNames, " / "),
		ISBN:              isbnPattern.FindString(originalName),
		CoverURL:          cover,
		OfficialPageURL:   strings.ReplaceAll(cfg.PageURLTemplate, "{id}", entry.ID),
		OfficialPDFURL:    officialURL,
		OfficialPDFURLs:   pdfURLs,
		OriginalPDFName:   originalName,
		ResourceType:      resourceType,
		FileSize:          pdf.Size,
		MD5:               strings.ToLower(strings.TrimSpace(pdf.MD5)),
		UpstreamUpdatedAt: updatedAt,
		CreateTime:        createdAt,
		Tags:              normalizedTags,
	}
}
