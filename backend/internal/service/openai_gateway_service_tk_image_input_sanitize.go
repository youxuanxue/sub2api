package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// TK image input sanitization: detection and cleanup of image_url/input_image
// content parts in OpenAI request bodies, including empty base64 data URI
// stripping. Extracted from openai_gateway_service.go to reduce upstream merge
// surface.

func openAIRequestBodyMayContainImageInput(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	root := parseRawJSONView(body)
	input := root.Get("input")
	messages := root.Get("messages.#-1")
	return openAIJSONValueMayContainImageInput(input) || openAIJSONValueMayContainImageInput(messages)
}

func openAIJSONValueMayContainImageInput(value gjson.Result) bool {
	if !value.Exists() {
		return false
	}
	if value.IsArray() {
		found := false
		value.ForEach(func(_, item gjson.Result) bool {
			if openAIJSONValueMayContainImageInput(item) {
				found = true
				return false
			}
			return true
		})
		return found
	}
	if value.IsObject() {
		if strings.TrimSpace(value.Get("type").String()) == "input_image" || value.Get("image_url").Exists() {
			return true
		}
		return openAIJSONValueMayContainImageInput(value.Get("content"))
	}
	return false
}

func openAIRequestBodyMayContainEmptyBase64InputImage(body []byte) bool {
	if len(body) == 0 || !openAIRequestBodyMayContainEmptyBase64DataURI(body) || !openAIRequestBodyMayContainInputImageToken(body) {
		return false
	}
	input := parseRawJSONView(body).Get("input")
	if !input.Exists() {
		return false
	}
	return openAIJSONValueMayContainEmptyBase64InputImage(input)
}

func openAIRequestBodyMayContainInputImageToken(body []byte) bool {
	if bytes.Contains(body, []byte("input_image")) {
		return true
	}
	// JSON 字符串任意字符都可能被 unicode escape，遇到 \u 时交给 gjson 解码后的结构扫描兜底。
	return JSONMayEscapePlainASCII(body)
}

func openAIJSONValueMayContainEmptyBase64InputImage(value gjson.Result) bool {
	if !value.Exists() {
		return false
	}
	if value.IsArray() {
		found := false
		value.ForEach(func(_, item gjson.Result) bool {
			if openAIJSONValueMayContainEmptyBase64InputImage(item) {
				found = true
				return false
			}
			return true
		})
		return found
	}
	if value.IsObject() {
		var (
			itemType     string
			imageURL     string
			content      gjson.Result
			seenType     bool
			seenImageURL bool
			seenContent  bool
		)
		value.ForEach(func(key, v gjson.Result) bool {
			switch key.Str {
			case "type":
				if !seenType {
					seenType = true
					itemType = strings.TrimSpace(v.String())
				}
			case "image_url":
				if !seenImageURL {
					seenImageURL = true
					imageURL = v.String()
				}
			case "content":
				if !seenContent {
					seenContent = true
					content = v
				}
			}
			return !seenType || !seenImageURL || !seenContent
		})
		if itemType == "input_image" && isEmptyBase64DataURI(imageURL) {
			return true
		}
		if seenContent {
			return openAIJSONValueMayContainEmptyBase64InputImage(content)
		}
		return false
	}
	return false
}

func sanitizeEmptyBase64InputImagesInOpenAIBody(body []byte) ([]byte, bool, error) {
	if !openAIRequestBodyMayContainEmptyBase64InputImage(body) {
		return body, false, nil
	}

	var reqBody map[string]any
	if err := json.Unmarshal(body, &reqBody); err != nil {
		return body, false, fmt.Errorf("sanitize request body: %w", err)
	}
	if !sanitizeEmptyBase64InputImagesInOpenAIRequestBodyMap(reqBody) {
		return body, false, nil
	}
	normalized, err := marshalOpenAIUpstreamJSON(reqBody)
	if err != nil {
		return body, false, fmt.Errorf("serialize sanitized request body: %w", err)
	}
	return normalized, true, nil
}

func sanitizeEmptyBase64InputImagesInOpenAIRequestBodyMap(reqBody map[string]any) bool {
	if reqBody == nil {
		return false
	}
	input, ok := reqBody["input"]
	if !ok {
		return false
	}
	normalizedInput, changed := sanitizeEmptyBase64InputImagesInOpenAIInput(input)
	if !changed {
		return false
	}
	reqBody["input"] = normalizedInput
	return true
}

func sanitizeEmptyBase64InputImagesInOpenAIInput(input any) (any, bool) {
	items, ok := input.([]any)
	if !ok {
		return input, false
	}

	normalizedItems := make([]any, 0, len(items))
	changed := false
	for _, item := range items {
		itemMap, ok := item.(map[string]any)
		if !ok {
			normalizedItems = append(normalizedItems, item)
			continue
		}
		if shouldDropEmptyBase64InputImagePart(itemMap) {
			changed = true
			continue
		}
		content, ok := itemMap["content"]
		if !ok {
			normalizedItems = append(normalizedItems, itemMap)
			continue
		}
		parts, ok := content.([]any)
		if !ok {
			normalizedItems = append(normalizedItems, itemMap)
			continue
		}

		normalizedParts := make([]any, 0, len(parts))
		itemChanged := false
		for _, part := range parts {
			if shouldDropEmptyBase64InputImagePart(part) {
				changed = true
				itemChanged = true
				continue
			}
			normalizedParts = append(normalizedParts, part)
		}
		if itemChanged {
			if len(normalizedParts) == 0 {
				continue
			}
			itemMap["content"] = normalizedParts
		}
		normalizedItems = append(normalizedItems, itemMap)
	}
	if !changed {
		return input, false
	}
	return normalizedItems, true
}

func shouldDropEmptyBase64InputImagePart(part any) bool {
	partMap, ok := part.(map[string]any)
	if !ok {
		return false
	}
	typeValue, _ := partMap["type"].(string)
	if strings.TrimSpace(typeValue) != "input_image" {
		return false
	}
	imageURL, _ := partMap["image_url"].(string)
	return isEmptyBase64DataURI(imageURL)
}

func isEmptyBase64DataURI(raw string) bool {
	if !strings.HasPrefix(raw, "data:") {
		return false
	}
	rest := strings.TrimPrefix(raw, "data:")
	semicolonIdx := strings.Index(rest, ";")
	if semicolonIdx < 0 {
		return false
	}
	rest = rest[semicolonIdx+1:]
	if !strings.HasPrefix(rest, "base64,") {
		return false
	}
	payload := strings.TrimPrefix(rest, "base64,")
	for i := 0; i < len(payload); {
		if b := payload[i]; b < 0x80 {
			if b != ' ' && b != '\t' && b != '\n' && b != '\r' && b != '\v' && b != '\f' {
				return false
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(payload[i:])
		if !unicode.IsSpace(r) {
			return false
		}
		i += size
	}
	return true
}

func openAIRequestBodyMayContainEmptyBase64DataURI(body []byte) bool {
	if JSONMayEscapePlainASCII(body) {
		return true
	}
	rest := body
	for {
		idx := bytes.Index(rest, openAIBase64PrefixBytes)
		if idx < 0 {
			return false
		}
		i := idx + len(openAIBase64PrefixBytes)
		for i < len(rest) {
			b := rest[i]
			switch b {
			case '"':
				return true
			case ' ', '\t', '\n', '\r':
				i++
			case '\\':
				if i+1 >= len(rest) {
					return true
				}
				switch rest[i+1] {
				case 't', 'n', 'r', 'f', 'u':
					// 可能是转义空白（如 \n/\t/\u0020/\u3000），继续或保守放行
					if rest[i+1] == 'u' {
						return true
					}
					i += 2
				default:
					// 非空白转义（如 \/），不为空
					goto nextMatch
				}
			default:
				if b >= 0x80 {
					// 可能是多字节 Unicode 空白，保守交由结构扫描判定
					return true
				}
				goto nextMatch
			}
		}
		if i >= len(rest) {
			return true
		}
	nextMatch:
		rest = rest[idx+len(openAIBase64PrefixBytes):]
	}
}

var openAIBase64PrefixBytes = []byte("base64,")
