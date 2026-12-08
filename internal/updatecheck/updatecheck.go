package updatecheck

import (
  "encoding/json"
  "fmt"
  "io"
  "net/http"
  "strings"
  "time"
)

const Copyright = "Copyright © 2026 gaosichun540（ken · https://x.com/gaosichun540）"

type Result struct {
  Ok bool `json:"ok"`
  Current string `json:"current"`
  Latest string `json:"latest"`
  Available bool `json:"available"`
  Message string `json:"message"`
  ReleaseURL string `json:"releaseUrl"`
  DownloadURL string `json:"downloadUrl"`
}

func Normalize(v string) string {
  v = strings.TrimSpace(v)
  v = strings.TrimPrefix(v, "v")
  v = strings.TrimPrefix(v, "V")
  if i := strings.IndexAny(v, "+-"); i >= 0 { v = v[:i] }
  return v
}

func Check(owner, repo, current string) (Result, error) {
  current = Normalize(current)
  url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", owner, repo)
  req, _ := http.NewRequest(http.MethodGet, url, nil)
  req.Header.Set("Accept", "application/vnd.github+json")
  req.Header.Set("User-Agent", repo+"-update-check")
  client := &http.Client{Timeout: 20 * time.Second}
  resp, err := client.Do(req)
  if err != nil { return Result{Ok:false, Current:current, Message:err.Error()}, err }
  defer resp.Body.Close()
  body, _ := io.ReadAll(resp.Body)
  if resp.StatusCode == 404 {
    return Result{Ok:false, Current:current, Message:"尚未发布 GitHub Release"}, nil
  }
  if resp.StatusCode >= 300 {
    return Result{Ok:false, Current:current, Message:fmt.Sprintf("HTTP %d", resp.StatusCode)}, nil
  }
  var raw map[string]any
  if err := json.Unmarshal(body, &raw); err != nil { return Result{Ok:false, Current:current, Message:err.Error()}, err }
  latest := Normalize(fmt.Sprint(raw["tag_name"]))
  available := latest != "" && latest != current // semver compare simplified in callers if needed
  // naive greater: string compare not enough; treat unequal as maybe-update and let UI show both
  if latest != "" {
    available = latest != current
  }
  rel, _ := raw["html_url"].(string)
  return Result{Ok:true, Current:current, Latest:latest, Available:available, Message:fmt.Sprintf("current=%s latest=%s", current, latest), ReleaseURL:rel}, nil
}
