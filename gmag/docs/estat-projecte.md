# Estat i continuïtat — MuMax-server GMAG

2026-12-11. Fork públic de mumax/3, base exacta 6e5c98bb66735e09d35f28145f337755c0893e79. Branca d'integració gmag-server, master upstream intacta; contractes en branca docs/gmag-gpu-control-contract. Cap canvi al simulador o servidor original en aquest lot. Informació operativa privada i detalls dels equips es conserven fora d'aquest fork.

## Evidència acreditada per l'operador abans del fork
- M0: Go 1.26.8 linux/amd64, CGO_ENABLED=0, builds Linux ELF x86-64 estàtic i Windows PE32+ x86-64 correctes al commit base. Executable Linux -h correcte des de disc local després de corregir permisos del fitxer copiat. No execució Windows encara.
- M1.1: servidor original recompilat HTTP i RPC WhatsTheTime correctes en namespace aïllat de xarxa, sense GPU visibles.
- M1.2: simulació mínima real amb CUDA i servidor recompilat, una GPU física visible, malla 16x16x1; exitstatus 0, table.txt i OVF generats, fair-share actualitzat, cua FINISHED. Anomalia menor al missatge d'adreça GUI en loopback, sense afectar resultats, pendent. No prova distribuïda multimàquina ni validació del servidor modificat.
- M1.3 Windows ajornada per instrucció expressa de l'operador, així com totes les proves noves als equips del laboratori mentre hi ha simulacions de producció. No aturar cap node, inclòs el node de cua d'origen. No desplegament.

## Decisions i pla
Go, conservar motor oficial i reutilitzar protocol/planificador quan compatible; coordinador general extern futur independent. Proposta de gestor GPU per UUID, permís/activitat/certesa separats, drenatge, persistència, API autenticada i mock-mumax. Vegeu arquitectura.md, contracte-gpu.md i pla-validacio.md. No hi ha codi nou implementat ni proves noves executades.
M0 completada; M1 Linux validada, Windows pendent; M2 interoperabilitat pendent; M3/M4/M5 disseny, implementació i proves pendents; M6 desplegament pendent. Es permet avançar disseny i proves de programari aïllades, sense substituir validació física.
Següent pas: revisar contractes, definir interfície Go interna i tests del gestor independent de CUDA; decidir mecanisme de correlació UUID/ordinal i semàntica de claim incert abans d'integrar el bucle. Mock i proves unitàries abans de canviar el planificador. No fusionar a gmag-server sense revisió/autorització. No fer proves als ordinadors del grup ara.
