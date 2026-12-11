# Pla de validació — MuMax-server GMAG

Estat: criteris previstos, no resultats nous. Proves de desenvolupament sense CUDA ni serveis de producció.

## M0–M6
M0: compilació original Linux/Windows des del mateix commit. M1: HTTP/RPC, simulació mínima real Linux, execució Windows. M2: interoperabilitat de nodes originals/modificats en xarxa aïllada. M3: control individual. M4: drenatge i reconciliació. M5: persistència/API/UI. M6: validació integral física i desplegament autoritzat. M1 Windows i M2 físics ajornats per l'operador; disseny i unit tests M3/M4 poden avançar sense donar per superades les portes prèvies.

## Proves unitàries (sense simulador)
- Inicialització bloquejada, identificadors duplicats/absents/mapping ambigu, enable/disable idempotents, cap token amb permís fals.
- Reclamar i finalitzar normalment, dos recursos independents, token tardà/duplicat rebutjat, no doble concessió.
- Barreres deterministes en lloc de sleeps per a disable abans, durant i després de claim. Disable mentre RPC torna empty, ID, timeout ambigu; no altra crida quan drenat; ID concedit es completa; incertesa no alliberada. Habilitació durant drenatge.
- Fallada de procés, finalització pendent, fallada de publicació, caiguda del coordinador, persistència fallida, recuperació després de reinici amb operació incerta. No confondre cancel·lació de context amb no concessió.
- Drain all, zero GPU habilitades, nova GPU desconeguda, reordenació d'ordinal, configuració corrupta. Verificar no locks durant I/O. Executar go test i go test -race quan entorn ho permeti.

## Simulador extern mock-mumax (Go)
Executable independent sota gmag/tests/mock-mumax; configurable per fitxer/entorn, no necessita CUDA. Implementar únicament comportament de CLI necessari: -test -v, -test -gpu=N, execució amb -gpu, -http, -cache, -f=0 i URL input. GPU virtuals identificades per fixture, logs i durada controlables, sortida stdout/stderr, exit code configurable, resultats sintètics marcats inequívocament com a tals. Permetre barrera d'inici/fi i error controlat; evitar sleeps com a sincronització principal. Reutilitzar httpfs quan escaigui, sense modificar paquets de producció per acomodar mock. No simular una validació CUDA ni una transcripció científica.
Tests d'integració en directoris temporals i xarxa aïllada sense rutes a producció. El servidor original escolta totes les interfícies disponibles malgrat -l; no n'hi ha prou amb canviar el port. Simular servidor d'origen i node de còmput, retard/perdua de resposta després de concessió, error HTTP, treball en curs, cua disponible amb zero GPU. Assertar nombre de claims, execucions, resultats, absència de duplicacions dins l'abast verificat i estat final. Usar control de temps injectable quan possible.
Proves API: credencial absent/incorrecta, POST vàlid, GET no mutador, generació obsoleta, persistència i lectura d'estat. No exposar API de test a la LAN.

## Registre i criteris de lliurament
Registrar commit exacte, Go/OS, ordres, resultats i límits; no publicar secrets ni dades locals. Compilar només ./cmd/mumax3-server i mock amb CGO_ENABLED=0 Linux/Windows; executar proves de servidor i paquets auxiliars pertinents, no exigir CUDA per tot el repositori upstream. Cap executable modificat lliurat com a validat sense compilació i proves reals de programari. Proves físiques pendents amb operador: Windows -h, arrencada aïllada, simulació real, interoperabilitat, UUID físic, drenatge amb càrrega i reinici. Cap prova als nodes actius sense finestra explícita. 
