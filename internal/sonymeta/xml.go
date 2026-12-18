// Package sonymeta verifies Sony sidecars against metadata embedded in media.
package sonymeta

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

const Limit = 4 << 20

// canonical retains every element, attribute and non-whitespace text value.
// Namespace aliases and attribute order do not change the result.
func canonical(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	d := xml.NewDecoder(bytes.NewReader(data))
	var result []any
	depth, roots := 0, 0
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
				if t.Name.Local != "NonRealTimeMeta" {
					return nil, errors.New("XML Sony inválido")
				}
			}
			depth++
			attrs := []xml.Attr{}
			for _, a := range t.Attr {
				if a.Name.Space != "xmlns" && (a.Name.Space != "" || a.Name.Local != "xmlns") {
					attrs = append(attrs, a)
				}
			}
			sort.Slice(attrs, func(i, j int) bool {
				if attrs[i].Name.Space != attrs[j].Name.Space {
					return attrs[i].Name.Space < attrs[j].Name.Space
				}
				return attrs[i].Name.Local < attrs[j].Name.Local
			})
			result = append(result, struct {
				Name xml.Name
				Attr []xml.Attr
			}{t.Name, attrs})
		case xml.EndElement:
			depth--
			result = append(result, t.Name)
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				if depth == 0 {
					return nil, errors.New("texto fora do XML")
				}
				result = append(result, string(t))
			}
		case xml.Directive:
			return nil, errors.New("diretivas XML não suportadas")
		}
	}
	if roots != 1 || depth != 0 {
		return nil, errors.New("XML incompleto")
	}
	return json.Marshal(result)
}

// Verify streams the MP4; it never loads the video into memory or changes it.
func Verify(ctx context.Context, sidecar, media string) error {
	f, err := os.Open(sidecar)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, Limit+1))
	_ = f.Close()
	if err != nil {
		return err
	}
	if len(data) > Limit {
		return errors.New("XML excede o limite")
	}
	expected, err := canonical(data)
	if err != nil {
		return err
	}
	video, err := os.Open(media)
	if err != nil {
		return err
	}
	defer func() { _ = video.Close() }()
	start, end := []byte("<NonRealTimeMeta"), []byte("</NonRealTimeMeta>")
	buf := make([]byte, 128<<10)
	var pending []byte
	collecting := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := video.Read(buf)
		pending = append(pending, buf[:n]...)
		if !collecting {
			if at := bytes.Index(pending, start); at >= 0 {
				pending = pending[at:]
				collecting = true
			} else if len(pending) > len(start) {
				pending = append([]byte(nil), pending[len(pending)-len(start):]...)
			}
		}
		if collecting {
			if at := bytes.Index(pending, end); at >= 0 {
				actual, err := canonical(pending[:at+len(end)])
				if err != nil {
					return err
				}
				if !bytes.Equal(expected, actual) {
					return errors.New("XML externo contém informações ausentes ou divergentes no MP4")
				}
				return nil
			}
			if len(pending) > Limit {
				return errors.New("XML embutido excede o limite")
			}
		}
		if readErr == io.EOF {
			return errors.New("XML Sony embutido não encontrado ou incompleto")
		}
		if readErr != nil {
			return fmt.Errorf("leitura do MP4: %w", readErr)
		}
	}
}
