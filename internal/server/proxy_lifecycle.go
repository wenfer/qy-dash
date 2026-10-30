package server

import (
	"net/http"
	"sync"
)

func (s *Server) acquireProxyOperation(w http.ResponseWriter, serverID string) (func(), bool) {
	value, _ := s.proxyOperations.LoadOrStore(serverID, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	if !lock.TryLock() {
		s.writeError(w, http.StatusConflict, "该主机正在执行代理核心操作，请等待完成后重试")
		return nil, false
	}
	return lock.Unlock, true
}
