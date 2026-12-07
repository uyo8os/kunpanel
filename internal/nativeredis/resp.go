package nativeredis

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type redisConn struct {
	net.Conn
	reader *bufio.Reader
}

func dialRedis(ctx context.Context, socket string) (*redisConn, error) {
	raw, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := raw.SetDeadline(deadline); err != nil {
		raw.Close()
		return nil, err
	}
	return &redisConn{raw, bufio.NewReader(raw)}, nil
}

func panelConnection(ctx context.Context, db int) (*redisConn, error) {
	if !ownUnit() || Version() == "" {
		return nil, fmt.Errorf("原生 Redis 未安装")
	}
	token, err := os.ReadFile(tokenPath())
	if err != nil {
		return nil, err
	}
	conn, err := dialRedis(ctx, Socket())
	if err != nil {
		return nil, fmt.Errorf("无法连接原生 Redis: %w", err)
	}
	if _, err = conn.call("AUTH", panelUser, string(token)); err == nil && db >= 0 {
		_, err = conn.call("SELECT", strconv.Itoa(db))
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func (c *redisConn) call(args ...string) (any, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(arg), arg)
	}
	if _, err := io.WriteString(c.Conn, b.String()); err != nil {
		return nil, err
	}
	budget := 4 << 20
	return c.reply(0, &budget)
}

func (c *redisConn) reply(depth int, budget *int) (any, error) {
	line, err := c.reader.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	*budget -= len(line)
	if *budget < 0 || depth > 6 || len(line) < 3 || line[len(line)-2] != '\r' {
		return nil, fmt.Errorf("Redis 响应格式或大小超限")
	}
	kind, value := line[0], string(line[1:len(line)-2])
	switch kind {
	case '+':
		return value, nil
	case '-':
		return nil, fmt.Errorf("Redis: %s", value)
	case ':':
		return strconv.ParseInt(value, 10, 64)
	case '$', '*':
		count, err := strconv.Atoi(value)
		if err != nil || count < -1 || count > *budget {
			return nil, fmt.Errorf("Redis 响应大小超限")
		}
		if count == -1 {
			return nil, nil
		}
		if kind == '$' {
			data := make([]byte, count+2)
			if _, err := io.ReadFull(c.reader, data); err != nil {
				return nil, err
			}
			*budget -= len(data)
			if *budget < 0 || data[count] != '\r' || data[count+1] != '\n' {
				return nil, fmt.Errorf("Redis 响应格式或大小超限")
			}
			return string(data[:count]), nil
		}
		if count > 8192 {
			return nil, fmt.Errorf("Redis 响应含有过多项目")
		}
		items := make([]any, count)
		for i := range items {
			items[i], err = c.reply(depth+1, budget)
			if err != nil {
				return nil, err
			}
		}
		return items, nil
	default:
		return nil, fmt.Errorf("Redis 返回未知响应")
	}
}
