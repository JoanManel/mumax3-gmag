# Arquitectura — MuMax-server GMAG

Estat: proposta inicial, 2026-12-11. Base oficial 6e5c98bb66735e09d35f28145f337755c0893e79. Objectiu: control manual i eventual coordinació externa de recursos GPU, sense substituir el motor de càlcul ni el planificador distribuït.

## Fronteres
- MuMax3 oficial: simulació numèrica i CUDA; es conserva el binari existent i la seva CLI.
- MuMax-server: servei de cua, fitxers, peers, fair-share, watchdog i processos. El servei de còmput és independent de la disponibilitat de GPU.
- Gestor local de GPU (nou, Go): inventari, autorització d'admissió, activitat, incertesa, persistència i transicions. És l'autoritat de les reclamacions del servidor local, no una reserva física contra aplicacions alienes.
- API i interfície web (noves): lectura de situació i peticions de canvi autenticades; consumeixen el mateix contracte. Un coordinador extern és opcional i no necessari per funcionar.
- Coordinador general GMAG: projecte separat, proposat en Python. No duplicar planificadors d'OCR o MuMax. No introduir dependències d'OCR en aquest fork.

## Codi de partida revisat
compute.go: DetectGPUs prova -test amb ordinals; RunComputeService posa índexs en un canal idle, extreu una GPU abans de WaitForJob, i torna la GPU al canal en defer. WaitForJob consulta FindJob periòdicament; FindJob invoca GiveJob remot. NewProcess crea directori i stdout per httpfs i invoca el simulador extern. Process.Run escriu liveness, resultat i fair-share. UpdateJob refresca cua.
que.go/user.go: GiveJob marca el treball en la memòria del node d'origen abans de retornar identificador. rpc.go: RPC GET, client amb timeout 2 s, sense autenticació en la implementació revisada. watchdog.go: pot reencuar treballs sense heartbeat segons estat de disc i memòria; no és un protocol d'assignació exactament-una-vegada. main.go: listeners també a altres interfícies; no confiar que -l aïlli un test. status.go: interfície existent, sense control GPU.
No reutilitzar Kill per al drenatge (termina el procés). No modificar la política de fair-share ni l'estructura de resultats sense necessitat i proves.

## Canvis proposats
1. Gestor Go amb API interna petita, sincronització explícita i tests independents de CUDA. Un únic camí autoritatiu per admetre reclamacions; cap lock sostingut durant RPC o procés extern.
2. Identitat GPU: UUID físic i ordinal efectiu de CUDA vinculats i comprovats; no derivar UUID de l'ordre de nvidia-smi. Detecció externa possible per NVML/nvidia-smi, però correlació amb ordinal real requereix disseny i validació. No autoritzar dispositius desconeguts, ambigüs o ocults. Respectar CUDA_VISIBLE_DEVICES.
3. Adaptar el bucle de còmput amb reclamació acotada, una concessió per GPU per defecte, comprovació d'admissió abans de cada RPC GiveJob. No multiplicar les reclamacions simultànies innecessàriament. Si un RPC ha començat abans del drenatge, conservar responsabilitat fins a reconciliació.
4. Afegir persistència d'intenció i operacions incertes, recuperació conservadora, després API i UI. Separar control administratiu del RPC distribuït antic; canvis autenticats, POST, bind loopback per defecte, credencials externes, cap secret al repositori.
5. Conservar compatibilitat de protocol antic quan sigui segur. No prometre exactament-una-vegada amb peers antics: estudiar extensió negociada de reclamació amb idempotència/identificació i reconciliació abans de cessions automàtiques sota incertesa.

## Fora d'abast inicial
Control de potència i temperatura, multi-simulació per GPU, concurrència amb inferència, aturada forçada, orquestració global, modificació de CUDA, reemplaçament de RPC o watchdog complet sense justificació. Monitoratge físic i controls de seguretat són independents. Una GPU lliure per al servidor no equival a GPU físicament lliure.
