# Comisión por silla

Para barberías y estéticas: registra quién atendió cada cobro, calcula su comisión y propinas, y arma el corte semanal. También puedes anotar efectivo. El corte es un reporte: **el módulo nunca mueve dinero**; todos los pagos llegan a la cuenta del negocio.

## Pantallas

### Cliente

Quien paga elige a quién le atendió, el servicio y, si quiere, una propina.

![Cliente: Lupita, Corte y $20 de propina; paga $200.00](docs/capturas/customer-390.png)

### Equipo

Quien cobra elige a la persona, el servicio y los extras. La pantalla solo propone el cobro: SALE todavía no puede verificar el pase del equipo, así que no muestra “Mi día”.

![Equipo: Beto prepara un corte con Cera](docs/capturas/team-390.png)

### Comercio

En **Corte** ves las comisiones y propinas de la semana, separadas entre cobros confirmados por SALE y efectivo que anotaste tú. En **Configurar** das de alta a tu equipo, servicios, extras y propinas.

<p align="center">
  <img src="docs/capturas/merchant-corte-390.png" width="32%" alt="Corte semanal en un teléfono, con cobros de SALE y efectivo anotado">
  <img src="docs/capturas/merchant-configurar-390.png" width="32%" alt="Configurar personas, servicios, extras y propinas">
</p>
<p align="center">
  <img src="docs/capturas/merchant-corte-1280.png" width="70%" alt="Corte semanal en una pantalla ancha">
</p>

## Qué guarda y qué cuenta

- Guarda apodos y porcentajes del equipo, servicios, extras, montos de propina, cobros y cortes semanales marcados como pagados. También guarda los cobros en efectivo que anotes.
- No guarda datos de quien paga. No pide su celular, tarjeta ni contraseña.
- No reparte dinero: SALE deposita los pagos en la cuenta del negocio. El corte solo te informa cuánto le toca a cada persona.
- El corte solo cuenta los cobros hechos con este módulo. No incluye otros cobros de SALE.
- El efectivo lo anotas tú; SALE no lo confirma. El equipo tampoco ve su día ni anota efectivo porque SALE aún no puede verificar su pase.
- [Peticiones para SALE](docs/peticiones-sale.md) resume lo que falta para ampliar esos flujos.

## Pruébalo

Necesitas Docker, Go 1.27, Node 24, `make` y `pnpm`.

1. Clona este repositorio.
2. Instala las pruebas: `cd e2e && pnpm install && pnpm exec playwright install chromium && cd ..`
3. Corre `make dev` y abre **http://localhost:8780** para simular los pagos y entrar como comercio.

## Comandos

| Comando         | Para qué                                                                                         |
| --------------- | ------------------------------------------------------------------------------------------------ |
| `make dev`      | Levanta SALE y el módulo                                                                         |
| `make check`    | Revisa formato, Go y TypeScript                                                                  |
| `make test`     | Pruebas del servidor                                                                             |
| `make conforme` | Revisa el contrato con SALE; necesita `make dev`                                                 |
| `make e2e`      | Prueba pagos completos en el navegador                                                           |
| `make audit`    | Revisa dependencias                                                                              |
| `make capturas` | Genera las imágenes de este README; necesita `make dev` y reemplaza los datos locales del módulo |
| `make stop`     | Apaga SALE y borra los datos locales de prueba                                                   |

## Siempre al día

La acción diaria **actualizar** busca cambios del kit y de SALE. Por eso no edites `kit/`: se reemplaza automáticamente.

## Para publicarlo

1. Comprueba `make check`, `make test`, `make e2e` y `make audit`.
2. Publica el servidor con HTTPS y PostgreSQL 18 o más reciente; antes de actualizarlo, corre `server migrate`.
3. Revisa `sale.module.json` y `icon.png`. SALE debe aprobar la ficha antes de que sus cambios se reflejen.
4. Pide a SALE una llave de registro. **Tú ejecutas** `make registro SALE=<dirección-de-SALE> DIRECCION=<dirección-de-tu-módulo>` y escribes la llave en tu terminal; este agente nunca lo hace.
5. Guarda el secreto que te devuelve SALE en tu servidor como `SALE_MODULE_SECRET`, nunca en el repositorio. Conserva las rutas de pantallas y eventos hasta que SALE apruebe la ficha.

Consulta el [contrato de SALE](kit/contract/README.md) para los detalles de registro y cambios de ficha.

## Licencia

[MIT](LICENSE). El módulo se basa en la [plantilla de SALE](https://github.com/sale-mx/sale-modulo); SALE no está afiliado a este módulo.
