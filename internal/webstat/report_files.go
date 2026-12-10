package webstat

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"kunpanel/internal/util"
)

type ReportFeed struct {
	SiteID string
	Path   string
}

type ReportWindow struct {
	Start, End time.Time // inclusive start, exclusive end
}

var siteLogRotation = regexp.MustCompile(`\.(?:[0-9]{8}_[0-9]{6}|[0-9]+|old)$`)

func originalLogName(name string) string {
	return siteLogRotation.ReplaceAllString(strings.TrimSuffix(name, ".gz"), "")
}

// walkReportLines reads the current logs, standard rotations and the panel's
// compressed archives without extracting archive members to the filesystem.
func walkReportLines(ctx context.Context, archiveDir string, window ReportWindow, feeds []ReportFeed, visit func(ReportFeed, string, int64, string)) error {
	byName := make(map[string]ReportFeed)
	dirs := make(map[string]bool)
	for _, feed := range feeds {
		byName[filepath.Base(feed.Path)] = feed
		dirs[filepath.Dir(feed.Path)] = true
	}
	if len(byName) == 0 {
		return nil
	}
	for dir := range dirs {
		files, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return err
			}
			feed, ok := byName[originalLogName(file.Name())]
			if !ok || !file.Type().IsRegular() || filepath.Dir(feed.Path) != dir {
				continue
			}
			filePath := filepath.Join(dir, file.Name())
			err := readReportFile(filePath, strings.HasSuffix(file.Name(), ".gz"), func(reader io.Reader) error {
				return scanReportLines(ctx, reader, feed, file.Name(), visit)
			})
			if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	archives, err := os.ReadDir(archiveDir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, archive := range archives {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := archive.Name()
		if !archive.Type().IsRegular() || !strings.HasPrefix(name, "nginx_") || !strings.HasSuffix(name, ".tar.gz") {
			continue
		}
		stamp := strings.TrimSuffix(strings.TrimPrefix(name, "nginx_"), ".tar.gz")
		t, err := time.ParseInLocation("20060102_150405", stamp, window.Start.Location())
		if err != nil || t.Before(window.Start) {
			continue
		}
		err = readReportFile(filepath.Join(archiveDir, name), true, func(reader io.Reader) error {
			archiveReader := tar.NewReader(reader)
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				header, err := archiveReader.Next()
				if err == io.EOF {
					return nil
				}
				if err != nil {
					return err
				}
				feed, ok := byName[originalLogName(path.Base(header.Name))]
				if !ok || header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
					continue
				}
				if err := scanReportLines(ctx, archiveReader, feed, name+"/"+path.Base(header.Name), visit); err != nil {
					return err
				}
			}
		})
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func readReportFile(name string, compressed bool, visit func(io.Reader) error) error {
	file, err := util.OpenRegularFile(name)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	data := io.LimitReader(file, info.Size())
	if !compressed {
		return visit(data)
	}
	unzip, err := gzip.NewReader(data)
	if err != nil {
		return err
	}
	defer unzip.Close()
	return visit(unzip)
}

func scanReportLines(ctx context.Context, source io.Reader, feed ReportFeed, name string, visit func(ReportFeed, string, int64, string)) error {
	reader := bufio.NewReaderSize(source, 64<<10)
	var line int64
	var partial []byte
	var oversized bool
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			if !oversized && len(partial)+len(data) <= 1<<20 {
				partial = append(partial, data...)
			} else {
				partial = nil
				oversized = true
			}
			continue
		}
		if !oversized && len(partial)+len(data) <= 1<<20 && (len(partial) > 0 || len(data) > 0) {
			if len(partial) > 0 {
				data = append(partial, data...)
			}
			visit(feed, name, line, strings.TrimRight(string(data), "\r\n"))
		}
		line++
		partial = partial[:0]
		oversized = false
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
