#!/usr/bin/env bash
# In the checks of GitHub: what another computer has built is put where the tests look for it.
set -e
zstd -dc images.tar.zst | docker load
zstd -dc programs.tar.zst | docker run --rm -i --user 0 -v omega-ci-bin:/b --entrypoint tar omega-base -C /b -x
zstd -dc interface.tar.zst | tar -x
rm images.tar.zst programs.tar.zst interface.tar.zst
