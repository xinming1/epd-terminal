package aggregator

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"esp-epd-server/internal/store"
)

const (
	// HitokotoHome 一言首页。管理后台和 README 都指向这里。
	HitokotoHome = "https://hitokoto.cn"
	// HitokotoDocs 一言语句接口说明。
	HitokotoDocs = "https://developer.hitokoto.cn/sentence/"
	// 文学、影视、诗词，最长 32 字，能放进底栏两行。
	hitokotoEndpoint = "https://v1.hitokoto.cn/?c=d&c=h&c=i&encode=json&min_length=4&max_length=32"
)

// HitokotoSentenceURL 一句的原文页。
func HitokotoSentenceURL(id string) string {
	return HitokotoHome + "/?uuid=" + url.QueryEscape(id)
}

// QuoteClient 每天向一言要一句，并落在本地。
type QuoteClient struct {
	Endpoint string
	client   *http.Client
	mu       sync.Mutex
}

// NewQuoteClient 构造客户端。httpc 为空时使用 3 秒超时。
// 固件心跳超时是 5 秒，拉取放在返回版本号之前，超时留短一点，失败则本次心跳仍能返回。
func NewQuoteClient(httpc *http.Client) *QuoteClient {
	if httpc == nil {
		httpc = &http.Client{Timeout: 3 * time.Second}
	}
	return &QuoteClient{Endpoint: hitokotoEndpoint, client: httpc}
}

// EnsureToday 保证 localDate 这一天已经有记录。
// 返回值表示屏幕上的句子是否因此换成了另一句。上游失败时不写库，调用方可以下次再试。
func (c *QuoteClient) EnsureToday(s *store.Store, localDate string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	has, err := s.HasQuoteOn(localDate)
	if err != nil {
		return false, err
	}
	if has {
		return false, nil
	}

	q, err := c.fetch()
	if err != nil {
		return false, err
	}
	q.FetchedOn = localDate

	before, err := s.DisplayQuoteID()
	if err != nil {
		return false, err
	}
	if err := s.UpsertQuoteFetch(q); err != nil {
		return false, err
	}

	stored, err := s.GetQuote(q.ID)
	if err != nil {
		return false, err
	}
	// 新的一天拉到未隐藏的句子时，清掉临时选择，让屏幕改到这句（默认句仍优先）。
	if !stored.Hidden {
		if err := s.PutSetting(store.SettingQuoteShowID, ""); err != nil {
			return false, err
		}
	}
	after, err := s.DisplayQuoteID()
	if err != nil {
		return false, err
	}
	return before != after, nil
}

type hitokotoResp struct {
	UUID     string  `json:"uuid"`
	Hitokoto string  `json:"hitokoto"`
	From     *string `json:"from"`
	FromWho  *string `json:"from_who"`
}

func (c *QuoteClient) fetch() (*store.Quote, error) {
	req, err := http.NewRequest(http.MethodGet, c.Endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "epd-terminal/quote")
	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hitokoto status %d", resp.StatusCode)
	}
	var raw hitokotoResp
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(raw.Hitokoto)
	id := strings.TrimSpace(raw.UUID)
	if id == "" || text == "" {
		return nil, fmt.Errorf("hitokoto empty sentence")
	}
	return &store.Quote{
		ID:     id,
		Text:   text,
		Source: deref(raw.From),
		Author: deref(raw.FromWho),
	}, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}
