# Source release procedure

The first target version is v0.1.0. The development reports do not authorize publication.

1. Verify each pull request, base branch, exact head, independent decision and required check. Merge through protected main in dependency order. Verify the merged tree and the main workflow before selecting the release commit.
2. Check for a previous tag, published release, retained archive or build in progress. Restore an existing artifact by trusted SHA-256. Stop on a missing pin, conflicting content or unknown outcome.
3. Freeze the exact P01–P16 matrix for the selected source, including assumptions and external tool identities. Verify the [stand run](evidence/README.md) against that tree. Record the immutable commit and result hashes in the release notes. Do not carry over a development verdict without checking the source and evidence.
4. Produce the unmodified Git tree as one gzip-compressed tar archive with a single `rattler-switch-0.1.0/` prefix. Exclude all local files, binaries, caches, test outputs and secrets. Use `git archive` on the exact commit and `gzip -n`. Store its SHA-256 and preserve the bytes for retries.
5. In an empty offline workspace check the archive digest and contents against that tree. Exercise a separate root Bazel module against the extracted library. Verify the positive verdict, lack of foreign assumptions and successful exit. Recheck the archive hash. Any discrepancy blocks the release.
6. Publish only the accepted source archive, checksum and release notes for the reviewed main commit. Verify the public tag target, downloads and digests. No installation or network configuration belongs to this release.
