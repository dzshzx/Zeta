package sshlink

import (
	"errors"
	"io"
	"net"
	"os"
	"regexp"
	"strings"
	"syscall"
)

var (
	unreachable = regexp.MustCompile(`(?i)ENETUNREACH|EHOSTUNREACH|unreachable`)
	timedOut    = regexp.MustCompile(`(?i)timeout|timed out|ETIMEDOUT`)
	refused     = regexp.MustCompile(`(?i)refused`)
)

// UserFacingError 表示已经按界面语言写好给用户看的错误，Classify/Describe 原样保留其文案，不再按底层网络关键词重判。
type UserFacingError interface {
	error
	UserFacing()
}

// Classify 把底层网络或 SSH 错误归类为结构化的 *Error；已是面向用户的错误（Problem、UserFacingError、*Error、
// *HostKeyChangedError）时原样返回。
func Classify(err error) error {
	if err == nil {
		return nil
	}
	var problem Problem
	var userFacing UserFacingError
	var sshErr *Error
	var changed *HostKeyChangedError
	var dns *net.DNSError
	text := err.Error()
	switch {
	case errors.As(err, &problem), errors.As(err, &userFacing), errors.As(err, &sshErr), errors.As(err, &changed):
		return err
	case errors.Is(err, ErrPassphraseMissing):
		return &Error{Code: CodePassphraseRequired}
	case errors.As(err, &dns):
		return &Error{Code: CodeHostNotFound}
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), unreachable.MatchString(text):
		return &Error{Code: CodeUnreachable}
	case errors.Is(err, os.ErrDeadlineExceeded), timedOut.MatchString(text):
		return &Error{Code: CodeTimeout}
	case errors.Is(err, syscall.ECONNREFUSED), refused.MatchString(text):
		return &Error{Code: CodeRefused}
	case strings.Contains(text, "no common algorithm"):
		return &Error{Code: CodeNoCommonAlgorithm, Detail: clip(text, 160)}
	case errors.Is(err, io.EOF), strings.Contains(text, "connection reset"):
		return &Error{Code: CodeConnectionReset}
	}
	return err
}

// Describe 把连接时的出错翻成一句按当前界面语言给人看的话。系统给的说明文字随系统和语言变，先看错误的类型，再看说明里的关键词。
func Describe(err error) string {
	if err == nil {
		return ""
	}
	classified := Classify(err)
	var problem Problem
	var userFacing UserFacingError
	var sshErr *Error
	var changed *HostKeyChangedError
	switch {
	case errors.As(classified, &problem):
		return string(problem)
	case errors.As(classified, &userFacing), errors.As(classified, &sshErr), errors.As(classified, &changed):
		return classified.Error()
	}
	return clip(classified.Error(), 200)
}
