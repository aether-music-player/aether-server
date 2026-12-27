// Splits a path list into request-sized chunks. A size below 1 is clamped to 1
// so a bad limit can never loop forever or drop paths.
function clampSize(size: number): number {
    return Math.max(1, Math.floor(size))
}

// chunkPaths splits paths into consecutive chunks of at most `size` entries.
export function chunkPaths(paths: string[], size: number): string[][] {
    const n = clampSize(size)
    const out: string[][] = []
    for (let i = 0; i < paths.length; i += n) {
        out.push(paths.slice(i, i + n))
    }
    return out
}

// The folder of a path: the text before its last "/", or "" for a bare name.
function folderOf(path: string): string {
    const slash = path.lastIndexOf('/')
    return slash < 0 ? '' : path.slice(0, slash)
}

// chunkByFolder keeps whole directories together: groups paths by folder (in
// first-seen order) and packs the groups greedily into chunks of at most `size`.
// A folder larger than `size` is cut into several chunks.
export function chunkByFolder(paths: string[], size: number): string[][] {
    const n = clampSize(size)
    const groups = new Map<string, string[]>()
    for (const p of paths) {
        const key = folderOf(p)
        const group = groups.get(key)
        if (group) {
            group.push(p)
        } else {
            groups.set(key, [p])
        }
    }

    const out: string[][] = []
    let current: string[] = []
    for (const group of groups.values()) {
        // Start a new chunk rather than split a folder that would not fit beside
        // the folders already packed.
        if (current.length > 0 && current.length + group.length > n) {
            out.push(current)
            current = []
        }
        for (const path of group) {
            if (current.length === n) {
                out.push(current)
                current = []
            }
            current.push(path)
        }
    }
    if (current.length > 0) out.push(current)
    return out
}
