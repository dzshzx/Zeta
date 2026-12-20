package migratev2

import (
	_ "embed"
	"encoding/json"
)

//go:embed testdata/session_id_vectors.json
var sessionIDVectorsJSON []byte

// SessionIDVector 是 Go 与 Kotlin 双端共享的 SessionIDPattern 校验测试向量。
type SessionIDVector struct {
	ID    string `json:"id"`
	Valid bool   `json:"valid"`
	Note  string `json:"note"`
}

// SessionIDVectorSet 描述双端共享的 SessionIDPattern 正则与全部正负向测试向量。
type SessionIDVectorSet struct {
	Pattern string            `json:"pattern"`
	Cases   []SessionIDVector `json:"cases"`
}

// SessionIDVectors 返回内嵌的 Go/Kotlin 双端共享 SessionIDPattern 测试向量。
func SessionIDVectors() (SessionIDVectorSet, error) {
	var set SessionIDVectorSet
	if err := json.Unmarshal(sessionIDVectorsJSON, &set); err != nil {
		return SessionIDVectorSet{}, err
	}
	return set, nil
}
