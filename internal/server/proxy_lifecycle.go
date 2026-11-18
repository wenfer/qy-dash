package server

import (
	"net/http"
	"sync"
)

func (s *Server) acquireProxyOperation(w http.ResponseWriter, serverID string) (func(), bool) {
	unlock, ok := s.tryProxyOperation(serverID)
	if !ok {
		s.writeError(w, http.StatusConflict, "该主机正在执行代理核心操作，请等待完成后重试")
	}
	return unlock, ok
}

// tryProxyOperation 是不依赖 ResponseWriter 的锁入口，供批量修复等
// 需要对多台主机分别加锁、统一汇总结果的场景使用。
func (s *Server) tryProxyOperation(serverID string) (func(), bool) {
	value, _ := s.proxyOperations.LoadOrStore(serverID, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	if !lock.TryLock() {
		return nil, false
	}
	return lock.Unlock, true
}
