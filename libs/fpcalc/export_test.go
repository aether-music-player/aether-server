package fpcalc

// MaxProcs reports how many fpcalc processes c lets run at once; 0 means no
// limit. Test-only.
func MaxProcs(c *Client) int { return cap(c.sem) }
