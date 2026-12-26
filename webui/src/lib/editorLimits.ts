import type { MetadataCapabilities } from '@/types/metadata'

// The per-request path caps the metadata editor splits work by.
export interface EditorLimits {
    read_paths: number
    write_paths: number
    identify_paths: number
}

// Used while capabilities are unknown or the server did not report a limit.
export const DEFAULT_LIMITS: EditorLimits = {
    read_paths: 50,
    write_paths: 50,
    identify_paths: 25
}

// limitsFrom takes the caps the server reports, replacing any missing or
// non-positive value with its default.
export function limitsFrom(caps: MetadataCapabilities | undefined): EditorLimits {
    const server = caps?.limits
    const pick = (value: number | undefined, fallback: number): number =>
        value !== undefined && value > 0 ? value : fallback
    return {
        read_paths: pick(server?.read_paths, DEFAULT_LIMITS.read_paths),
        write_paths: pick(server?.write_paths, DEFAULT_LIMITS.write_paths),
        identify_paths: pick(server?.identify_paths, DEFAULT_LIMITS.identify_paths)
    }
}
