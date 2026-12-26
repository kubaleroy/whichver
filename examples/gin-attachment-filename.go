// gin put the name of a download into the Content-Disposition header without
// escaping it, so a quote in it could give the file another name
// (CVE-2023-29401).
// whichver: package = go:github.com/gin-gonic/gin
// whichver: advisory = GHSA-2c4m-59x9-fr2g
// whichver: absent-if = stderr~c\.FileAttachment undefined

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

func main() {
	if err := os.WriteFile("/tmp/file", []byte("x"), 0o600); err != nil {
		panic(err)
	}
	r := gin.New()
	r.GET("/", func(c *gin.Context) {
		c.FileAttachment("/tmp/file", `a.txt"; filename="marker.bat`)
	})
	req, _ := http.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	h := w.Header().Get("Content-Disposition")
	switch {
	case strings.Contains(h, `; filename="marker.bat"`):
		fmt.Println("whichver: affected header is", h)
	case h != "":
		fmt.Println("whichver: unaffected")
	}
}
