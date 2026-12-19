package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"bot/internal/domain/learner"

	"gopkg.in/yaml.v3"
)

var (
	ErrMCPAccessToken = errors.New("доступ к MCP не подтверждён")
	errMCPFile        = errors.New("не удалось открыть файл MCP_CREDENTIALS_FILE")
	errMCPCredentials = errors.New("недопустимый формат файла учётных данных MCP")
)

type MCP struct {
	DatabasePath string
	TokenDigest  [sha256.Size]byte
	Credentials  []MCPCredential
}

type MCPCredential struct {
	LearnerID   learner.ID
	TokenDigest [sha256.Size]byte
}

func MCPPublicURL() (*url.URL, error) {
	raw := strings.TrimSpace(os.Getenv("MCP_PUBLIC_URL"))
	if raw == "" {
		return nil, nil
	}
	value, err := url.Parse(raw)
	if err != nil || value.Scheme != "https" || value.Hostname() == "" || value.Path != "/mcp" ||
		value.RawPath != "" || value.User != nil || value.RawQuery != "" || value.ForceQuery || value.Fragment != "" {
		return nil, errors.New("MCP_PUBLIC_URL должен быть HTTPS-адресом с путём /mcp")
	}
	return value, nil
}

func LoadMCP() (MCP, error) {
	token := os.Getenv("MCP_ACCESS_TOKEN")
	if _, ok := parseDigest(token); !ok {
		return MCP{}, ErrMCPAccessToken
	}

	file, err := os.Open(os.Getenv("MCP_CREDENTIALS_FILE"))
	if err != nil {
		return MCP{}, errMCPFile
	}

	defer file.Close()

	credentials, err := readMCPCredentials(file)
	if err != nil {
		return MCP{}, err
	}

	return MCP{DatabasePath: SQLitePath(""), TokenDigest: sha256.Sum256([]byte(token)), Credentials: credentials}, nil
}

func readMCPCredentials(reader io.Reader) ([]MCPCredential, error) {
	var file struct {
		Credentials []struct {
			LearnerID string `yaml:"learner_id"`
			Digest    string `yaml:"token_sha256"`
		} `yaml:"credentials"`
	}

	decoder := yaml.NewDecoder(reader)
	decoder.KnownFields(true)

	if err := decoder.Decode(&file); err != nil || len(file.Credentials) == 0 {
		return nil, errMCPCredentials
	}

	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errMCPCredentials
	}

	credentials := make([]MCPCredential, 0, len(file.Credentials))
	digests := make(map[[sha256.Size]byte]bool, len(file.Credentials))

	for _, entry := range file.Credentials {
		id, err := strconv.ParseInt(entry.LearnerID, 10, 64)
		digest, ok := parseDigest(entry.Digest)

		if err != nil || id <= 0 || !ok || digests[digest] {
			return nil, errMCPCredentials
		}

		digests[digest] = true
		credentials = append(credentials, MCPCredential{LearnerID: learner.ID(id), TokenDigest: digest})
	}

	return credentials, nil
}

func parseDigest(value string) ([sha256.Size]byte, bool) {
	var digest [sha256.Size]byte
	if len(value) != hex.EncodedLen(len(digest)) || strings.ToLower(value) != value {
		return digest, false
	}

	_, err := hex.Decode(digest[:], []byte(value))

	return digest, err == nil
}
