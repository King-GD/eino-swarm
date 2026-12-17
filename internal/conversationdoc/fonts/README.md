# Offline PDF typeface

`ExportSans.ttf.gz` is the regular-weight BMP subset of [Noto Sans SC](https://github.com/google/fonts/tree/main/ofl/notosanssc) under the [SIL Open Font License](OFL.txt).
The source file `NotoSansSC[wght].ttf` had SHA-256 `a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da`.
The application embeds this asset and subsets it again per document. It makes no font request during export.

The subset was made with fontTools 4.55.3. Save the source as `NotoSansSC.ttf`, then run

```sh
python -m fontTools.varLib.instancer NotoSansSC.ttf wght=400 --output regular.ttf
pyftsubset regular.ttf --unicodes=U+0000-FFFF --name-IDs='*' --name-languages='*' --no-hinting --layout-features='' --output-file=ExportSans.ttf
gzip -nc -9 ExportSans.ttf > ExportSans.ttf.gz
```
