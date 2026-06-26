# PlaylistsApi

All URIs are relative to *http://localhost*

|Method | HTTP request | Description|
|------------- | ------------- | -------------|
|[**apiPlaylistsGet**](#apiplaylistsget) | **GET** /api/playlists | Get Playlists|
|[**apiPlaylistsPost**](#apiplaylistspost) | **POST** /api/playlists | Create Playlist (User)|

# **apiPlaylistsGet**
> apiPlaylistsGet()

Get all playlists visible to the current user.

### Example

```typescript
import {
    PlaylistsApi,
    Configuration
} from './api';

const configuration = new Configuration();
const apiInstance = new PlaylistsApi(configuration);

const { status, data } = await apiInstance.apiPlaylistsGet();
```

### Parameters
This endpoint does not have any parameters.


### Return type

void (empty response body)

### Authorization

[bearerAuth](../README.md#bearerAuth)

### HTTP request headers

 - **Content-Type**: Not defined
 - **Accept**: Not defined


### HTTP response details
| Status code | Description | Response headers |
|-------------|-------------|------------------|
|**200** | A list of playlists. |  -  |

[[Back to top]](#) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to Model list]](../README.md#documentation-for-models) [[Back to README]](../README.md)

# **apiPlaylistsPost**
> apiPlaylistsPost()

Create a new personal playlist.

### Example

```typescript
import {
    PlaylistsApi,
    Configuration
} from './api';

const configuration = new Configuration();
const apiInstance = new PlaylistsApi(configuration);

const { status, data } = await apiInstance.apiPlaylistsPost();
```

### Parameters
This endpoint does not have any parameters.


### Return type

void (empty response body)

### Authorization

[bearerAuth](../README.md#bearerAuth)

### HTTP request headers

 - **Content-Type**: Not defined
 - **Accept**: Not defined


### HTTP response details
| Status code | Description | Response headers |
|-------------|-------------|------------------|
|**201** | Playlist created. |  -  |

[[Back to top]](#) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to Model list]](../README.md#documentation-for-models) [[Back to README]](../README.md)

