# Vectors de conformitat G0.3 v1

Font normativa: [contracte G0.3 v1](https://github.com/JoanManel/servei-ocr/blob/3bca6be2ec2a3c34b91f699004f45e115efae805/v2/docs/coordinacio-gpu-G0.3-contracte-v1.md). Fitxer canònic: Servei-OCR v2/coordination/vectors.json; còpia byte-idèntica al fork MuMax, cmd/mumax3-server/internal/coordwire/vectors.json. Blob Git 4401cf0c66508c2203d33da0e228701bc181803e, SHA256 fitxer 0843e107f6b8444fdd40ea6e797925926c5eed2d47c96b0f144f6c4289bbd440. A ha de consumir aquest fitxer, no generar una segona especificació. No és configuració d'enrolament ni prova d'autorització.

- mapping: array de valors normativa, string canonical (bytes ASCII/UTF-8 sense newline) i SHA256. Els parells i àmbits són sintètics, el perfil multi-host serveix només de vector de serialització.
- operation: objecte POST base. positive: aplicar override sobre una còpia del base, comparar exactament canonical i sha256; enviar objecte amb ordre de claus/espais arbitraris. grant-max prova sintaxi del límit int64, no compromís de permís amb revisió exhaurida.
- invalid_operations: substituir exactament el camp indicat per valor indicat, esperar rebuig de validació. invalid_json_cases: duplicar action, afegir extra, eliminar action, afegir null després de l'objecte, arrel null, arrel array buida, objecte truncat.
- invalid_mappings: invertir ordre de scope_bindings, duplicar primer binding, invertir ordre gpu_keys, duplicar primera clau GPU, buidar claus primer scope, retirar darrer GPU de la unió, retirar segon GPU del primer scope respectivament. Cada mutació parteix d'una còpia del mapping original.
- uuid_conversion: parells wire/hex intern, conversió reversible sense canviar bytes.

Els validadors Python i Go només comproven sintaxi i bytes canònics. La futura frontera ha de classificar errors HTTP, aplicar pressupostos de transport, autenticar, comprovar llinatges i mapping persistent, autoritzar scope i impedir efectes en recuperació. Cap topall documental. Els tests de rebut complet, autorització i lifecycle són blocs posteriors. No executar contra serveis actius. Reversió: revert del bloc sense tocar bases de dades.
