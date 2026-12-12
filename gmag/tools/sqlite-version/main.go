// Diagnostic only: identify the SQLite engine embedded in the pinned driver.
package main

import (
 "database/sql"
 "fmt"
 "log"
 _ "modernc.org/sqlite"
)
func main(){
 db,e:=sql.Open("sqlite",":memory:");if e!=nil{log.Fatal(e)};defer db.Close()
 var version,source string
 if e=db.QueryRow("SELECT sqlite_version(), sqlite_source_id()").Scan(&version,&source);e!=nil{log.Fatal(e)}
 fmt.Println("SQLite version:",version)
 fmt.Println("SQLite source ID:",source)
}
