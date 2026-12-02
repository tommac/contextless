# Production access prefixes

The archived cohort contains the first 30,000 requests of each of the 54 numbered CacheMon Twitter Twemcache `sample10` streams, 1,620,000 requests in total. The original traces came from production in March 2020. All 54 files were available. Their recorded prefixes cover 15 to 1,350 seconds per cluster. The test covers the beginning of the released samples. Later traffic, diurnal changes, and TTL or write-specific behavior require separate traces and measurements.

The 24-byte little-endian source records use the format `<IQIq` (timestamp, object identifier, size, future-access position). Each record contributes one access, including records with identifier or size zero. Source order is preserved, including ties. The downloadable streams contain one little-endian unsigned 32-bit object number per access, assigned starting at one by order of first sight within each cluster. The replay uses only these object numbers. The data are suitable for an object-hit experiment with capacity expressed in equal-sized slots.

## Verify and reproduce

```sh
study=examples/obsidian/creativity-transfer
python3 "$study/twitter_data.py" unpack "$study/twitter-prefixes.tar.gz" /tmp/twitter-replay
python3 "$study/twitter_data.py" fetch /tmp/twitter-refetch
```

Use empty directories for both commands. Offline verification checks the object IDs against all 54 recorded SHA-256 digests. Refetching uses Python 3, the `zstd` executable and HTTP range requests to public S3 objects. The manifest records the URL, ETag, total size and SHA-256 of the final requested range, the SHA-256 of the first 720,000 complete uncompressed source bytes per cluster, plus the projected stream's digest. The archive's SHA-256 is `b501cb350a5667895d9d3fc5e6a04409bdcfb50f56014fccd6bf6235d56a0686`.

## Attribution and license

Juncheng Yang, Yao Yue and K. V. Rashmi describe the original data collection in *A large scale analysis of hundreds of in-memory cache clusters at Twitter* (OSDI 2020). Juncheng Yang and CacheMon published the compiled, converted traces under the Creative Commons Attribution 4.0 International license. This project extracted the prefixes, renumbered identifiers, and removed the other record fields. The archive includes a copy of the attribution notice. [Paper](https://www.usenix.org/conference/osdi20/presentation/yang) · [Trace collection and license statement](https://github.com/cacheMon/cache_dataset#license) · [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)
