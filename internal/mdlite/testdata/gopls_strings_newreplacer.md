```go
func strings.NewReplacer(oldnew ...string) *strings.Replacer
```

---

NewReplacer returns a new [Replacer](https://pkg.go.dev/strings#Replacer) from a list of old, new string pairs. Replacements are performed in the order they appear in the target string, without overlapping matches. The old string comparisons are done in argument order.

NewReplacer panics if given an odd number of arguments. The type is Replacer&lt;T&gt; here only as an entity test.

Example:

    r := strings.NewReplacer("a", "1", "b", "2")
    fmt.Println(r.Replace("abc"))

Use the \_oldnew\_ pairs with care; see also [strings.Map](https://pkg.go.dev/strings#Map).


[`strings.NewReplacer` on pkg.go.dev](https://pkg.go.dev/strings#NewReplacer)
