```go
func fmt.Println(a ...any) (n int, err error)
```

---

Println formats using the default formats for its operands and writes to standard output. Spaces are always added between operands and a newline is appended. It returns the number of bytes written and any write error encountered.

For a generic container such as Box&lt;T&gt;, the default format of each operand is used:

    fmt.Println(Box[int]{1})
    // Output: {1}

- first item, see [fmt](https://pkg.go.dev/fmt) for the verbs
- second item with a very long text that must wrap onto continuation lines under the item text

> Note: Println does not take a format string; use Printf for that.

[`fmt.Println` on pkg.go.dev](https://pkg.go.dev/fmt#Println)
